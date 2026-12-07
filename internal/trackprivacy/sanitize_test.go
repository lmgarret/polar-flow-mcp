package trackprivacy

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
	"time"
)

// Test zones: explicit squares about 220 m × 230 m, so cut indices are obvious.
const (
	homeZone = `{"name":"home","polygon":[[46.5000,6.6000],[46.5020,6.6000],[46.5020,6.6030],[46.5000,6.6030]]}`
	workZone = `{"name":"work","polygon":[[46.5000,6.6200],[46.5020,6.6200],[46.5020,6.6230],[46.5000,6.6230]]}`
	// overlapZone overlaps the north-east quarter of home.
	overlapZone = `{"name":"overlap","polygon":[[46.5010,6.6015],[46.5040,6.6015],[46.5040,6.6050],[46.5010,6.6050]]}`
)

// Positions used to build tracks.
var (
	homeCentre = LatLon{46.5010, 6.6015}
	t0         = time.Date(2026, 12, 7, 7, 13, 42, 0, time.UTC)
)

func policyFor(t *testing.T, js string) *Policy {
	t.Helper()
	p, err := LoadPolicy(strings.NewReader(js))
	if err != nil {
		t.Fatalf("LoadPolicy: %v", err)
	}
	return p
}

// homePolicy is a policy with the home zone and extra top-level keys
// (",\"keep\":[]" style, leading comma included).
func homePolicy(t *testing.T, extra string) *Policy {
	t.Helper()
	return policyFor(t, `{"zones":[`+homeZone+`]`+extra+`}`)
}

// route interpolates between waypoints every ~3 m, waypoints included.
func route(wps ...LatLon) []LatLon {
	out := []LatLon{wps[0]}
	for i := 1; i < len(wps); i++ {
		a, b := wps[i-1], wps[i]
		n := int(math.Ceil(HaversineM(a, b) / 3))
		for k := 1; k <= n; k++ {
			f := float64(k) / float64(n)
			out = append(out, LatLon{a.Lat + f*(b.Lat-a.Lat), a.Lon + f*(b.Lon-a.Lon)})
		}
	}
	return out
}

// walk places points 1 s apart from start, each carrying every sensor.
func walk(start time.Time, pts ...LatLon) Activity {
	a := Activity{Sport: "running"}
	for i, ll := range pts {
		ele, hr, cad, pw := 400.0, 140, 85, 200
		a.Points = append(a.Points, Point{
			Time: start.Add(time.Duration(i) * time.Second),
			Lat:  ll.Lat, Lon: ll.Lon,
			EleM: &ele, HR: &hr, Cadence: &cad, PowerW: &pw,
		})
	}
	return a
}

func track(wps ...LatLon) Activity { return walk(t0, route(wps...)...) }

// Tracks shared between tests.

// sharedStreetTrack leaves home east and returns 4 m north of the outbound
// leg: the legs overlap for 300 m outside the zone.
func sharedStreetTrack() Activity {
	return track(homeCentre, LatLon{46.5010, 6.6069}, LatLon{46.50104, 6.6069}, LatLon{46.50104, 6.6015})
}

// disjointTrack leaves east and returns from the north; outside the zone
// the legs are never within 100 m of each other.
func disjointTrack() Activity {
	return track(homeCentre, LatLon{46.5010, 6.6150}, LatLon{46.5150, 6.6150}, LatLon{46.5150, 6.6015}, homeCentre)
}

// overlapFromEdgeTrack: the legs overlap from the zone edge out to 300 m,
// then diverge into a large loop.
func overlapFromEdgeTrack() Activity {
	return track(homeCentre, LatLon{46.5010, 6.6069}, LatLon{46.5010, 6.6150}, LatLon{46.5150, 6.6150},
		LatLon{46.5150, 6.6069}, LatLon{46.50104, 6.6069}, LatLon{46.50104, 6.6015})
}

// meetFarOutTrack: the legs only come within 15 m of each other ~400 m out
// along the outbound leg (~670 m back along the inbound one).
func meetFarOutTrack() Activity {
	return track(homeCentre, LatLon{46.5010, 6.6082}, LatLon{46.5010, 6.6150}, LatLon{46.5150, 6.6150},
		LatLon{46.5150, 6.6082}, LatLon{46.5011, 6.6082}, LatLon{46.5030, 6.6015}, LatLon{46.5015, 6.6015})
}

func oneWayTrack() Activity     { return track(homeCentre, LatLon{46.5010, 6.6300}) }
func homeToWorkTrack() Activity { return track(homeCentre, LatLon{46.5010, 6.6215}) }
func interiorPassTrack() Activity {
	return track(LatLon{46.5010, 6.5950}, LatLon{46.5010, 6.6080})
}

// farTrack is 5 km north of every test zone.
func farTrack(start time.Time) Activity {
	return walk(start, route(LatLon{46.5500, 6.6000}, LatLon{46.5500, 6.6300})...)
}

// lineCrossingTrack has two consecutive outside points, 10 s apart, whose
// straight line crosses home.
func lineCrossingTrack() Activity {
	a := track(LatLon{46.5010, 6.5950}, LatLon{46.5010, 6.5990})
	last := a.Points[len(a.Points)-1].Time
	b := walk(last.Add(10*time.Second), route(LatLon{46.5010, 6.6040}, LatLon{46.5010, 6.6080})...)
	a.Points = append(a.Points, b.Points...)
	return a
}

// sanitize runs Sanitize, fails on error, and checks the invariants every
// output must satisfy.
func sanitize(t *testing.T, p *Policy, in Activity) (Activity, Report) {
	t.Helper()
	out, rep, err := p.Sanitize(in)
	if err != nil {
		t.Fatalf("Sanitize: %v", err)
	}
	checkInvariants(t, p, in, out, rep)
	return out, rep
}

func checkInvariants(t *testing.T, p *Policy, in, out Activity, rep Report) {
	t.Helper()
	checkOutsideZones(t, p, out)
	checkNoFabrication(t, in, out, rep)
	if rep.PointsIn != len(in.Points) || rep.PointsOut != len(out.Points) {
		t.Errorf("points in/out = %d/%d, want %d/%d", rep.PointsIn, rep.PointsOut, len(in.Points), len(out.Points))
	}
	if rep.ZonesHit == nil || rep.Stripped == nil {
		t.Error("report slices must not be nil")
	}
	if rep.StartShiftS > 0 {
		t.Errorf("StartShiftS = %d, want ≤ 0", rep.StartShiftS)
	}
	checkNoNaN(t, rep)
}

// checkOutsideZones: no output point inside a zone, no drawn line crossing one.
func checkOutsideZones(t *testing.T, p *Policy, out Activity) {
	t.Helper()
	if len(out.Points) > 0 && out.Points[0].NewSegment {
		t.Error("first output point has NewSegment")
	}
	for i, pt := range out.Points {
		for _, z := range p.Zones() {
			if z.Polygon.Contains(pt.LatLon()) {
				t.Fatalf("output point %d is inside zone %s", i, z.Name)
			}
			if i > 0 && !pt.NewSegment && z.Polygon.CrossedBy(out.Points[i-1].LatLon(), pt.LatLon()) {
				t.Fatalf("line to output point %d crosses zone %s", i, z.Name)
			}
		}
	}
}

// checkNoFabrication: every output point, shifted back, is an input point.
func checkNoFabrication(t *testing.T, in, out Activity, rep Report) {
	t.Helper()
	type key struct {
		ns       int64
		lat, lon float64
	}
	seen := map[key]bool{}
	for _, pt := range in.Points {
		seen[key{pt.Time.UnixNano(), pt.Lat, pt.Lon}] = true
	}
	back := -time.Duration(rep.StartShiftS) * time.Second
	for i, pt := range out.Points {
		if !seen[key{pt.Time.Add(back).UnixNano(), pt.Lat, pt.Lon}] {
			t.Fatalf("output point %d is not an input point", i)
		}
	}
}

func checkNoNaN(t *testing.T, rep Report) {
	t.Helper()
	for name, v := range map[string]float64{
		"DistanceInM": rep.DistanceInM, "DistanceOutM": rep.DistanceOutM,
		"HeadTrimmedM": rep.HeadTrimmedM, "TailTrimmedM": rep.TailTrimmedM,
	} {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			t.Errorf("%s = %v", name, v)
		}
	}
}

func first(a Activity) LatLon { return a.Points[0].LatLon() }
func last(a Activity) LatLon  { return a.Points[len(a.Points)-1].LatLon() }

func TestHeadAndTailRemoved(t *testing.T) {
	p := homePolicy(t, "")
	_, rep := sanitize(t, p, sharedStreetTrack())
	if !reflect.DeepEqual(rep.ZonesHit, []string{"home"}) {
		t.Errorf("ZonesHit = %v", rep.ZonesHit)
	}
	if rep.HeadTrimmedM <= 0 || rep.TailTrimmedM <= 0 {
		t.Errorf("head/tail trimmed = %v/%v", rep.HeadTrimmedM, rep.TailTrimmedM)
	}
	if rep.InteriorCuts != 0 {
		t.Errorf("InteriorCuts = %d", rep.InteriorCuts)
	}
}

func TestLoopClosesOnSharedStreet(t *testing.T) {
	out, rep := sanitize(t, homePolicy(t, ""), sharedStreetTrack())
	if !rep.LoopAttempted || !rep.LoopClosed {
		t.Fatalf("attempted/closed = %v/%v", rep.LoopAttempted, rep.LoopClosed)
	}
	if d := HaversineM(first(out), last(out)); d > 15 {
		t.Errorf("ends %.1f m apart", d)
	}
}

func TestLoopStaysOpenOnDisjointLegs(t *testing.T) {
	out, rep := sanitize(t, homePolicy(t, ""), disjointTrack())
	if !rep.LoopAttempted || rep.LoopClosed {
		t.Fatalf("attempted/closed = %v/%v", rep.LoopAttempted, rep.LoopClosed)
	}
	plain, _ := sanitize(t, homePolicy(t, `,"close_loop":false`), disjointTrack())
	if first(out) != first(plain) || last(out) != last(plain) {
		t.Error("ends differ from the plain trim")
	}
	if len(out.Points) != len(plain.Points) {
		t.Errorf("%d points, plain trim has %d", len(out.Points), len(plain.Points))
	}
}

func TestLoopMinimisesExtraTrim(t *testing.T) {
	_, rep := sanitize(t, homePolicy(t, ""), overlapFromEdgeTrack())
	if !rep.LoopClosed {
		t.Fatal("loop not closed")
	}
	_, plain := sanitize(t, homePolicy(t, `,"close_loop":false`), overlapFromEdgeTrack())
	if extra := rep.HeadTrimmedM - plain.HeadTrimmedM; extra > 20 {
		t.Errorf("head trimmed %.1f m beyond the plain cut", extra)
	}
	if extra := rep.TailTrimmedM - plain.TailTrimmedM; extra > 20 {
		t.Errorf("tail trimmed %.1f m beyond the plain cut", extra)
	}
}

func TestMaxExtraTrimRespected(t *testing.T) {
	// Control: with the default limit the legs meet and the loop closes,
	// trimming about 400 m more at the head.
	out, rep := sanitize(t, homePolicy(t, ""), meetFarOutTrack())
	_, plain := sanitize(t, homePolicy(t, `,"close_loop":false`), meetFarOutTrack())
	if !rep.LoopClosed || HaversineM(first(out), last(out)) > 15 {
		t.Fatalf("control: closed = %v", rep.LoopClosed)
	}
	if extra := rep.HeadTrimmedM - plain.HeadTrimmedM; extra < 300 {
		t.Errorf("control: extra head trim %.1f m, want ~400", extra)
	}

	_, rep = sanitize(t, homePolicy(t, `,"max_extra_trim_m":200`), meetFarOutTrack())
	if !rep.LoopAttempted || rep.LoopClosed {
		t.Errorf("attempted/closed = %v/%v", rep.LoopAttempted, rep.LoopClosed)
	}
}

func TestOneWayNotClosed(t *testing.T) {
	_, rep := sanitize(t, homePolicy(t, ""), oneWayTrack())
	if rep.LoopAttempted {
		t.Error("loop attempted")
	}
	if rep.TailTrimmedM != 0 || rep.HeadTrimmedM <= 0 {
		t.Errorf("head/tail trimmed = %v/%v", rep.HeadTrimmedM, rep.TailTrimmedM)
	}
}

func TestDifferentZonesNotClosed(t *testing.T) {
	p := policyFor(t, `{"zones":[`+homeZone+`,`+workZone+`]}`)
	_, rep := sanitize(t, p, homeToWorkTrack())
	if rep.LoopAttempted {
		t.Error("loop attempted")
	}
	if !reflect.DeepEqual(rep.ZonesHit, []string{"home", "work"}) {
		t.Errorf("ZonesHit = %v", rep.ZonesHit)
	}
}

func TestInteriorPassIsCut(t *testing.T) {
	out, rep := sanitize(t, homePolicy(t, ""), interiorPassTrack())
	if rep.InteriorCuts != 1 {
		t.Errorf("InteriorCuts = %d", rep.InteriorCuts)
	}
	if n := countNewSegments(out); n != 1 {
		t.Errorf("%d points start a segment, want 1", n)
	}
	if rep.HeadTrimmedM != 0 || rep.TailTrimmedM != 0 || rep.LoopAttempted {
		t.Errorf("head/tail/loop = %v/%v/%v", rep.HeadTrimmedM, rep.TailTrimmedM, rep.LoopAttempted)
	}
	var within float64
	for i := 1; i < len(out.Points); i++ {
		if !out.Points[i].NewSegment {
			within += HaversineM(out.Points[i-1].LatLon(), out.Points[i].LatLon())
		}
	}
	if math.Abs(rep.DistanceOutM-within) > 0.1 {
		t.Errorf("DistanceOutM = %v, want %v", rep.DistanceOutM, within)
	}
	if rep.DistanceOutM > rep.DistanceInM-200 {
		t.Errorf("DistanceOutM %v counts the gap (in %v)", rep.DistanceOutM, rep.DistanceInM)
	}
}

func countNewSegments(a Activity) int {
	n := 0
	for _, pt := range a.Points {
		if pt.NewSegment {
			n++
		}
	}
	return n
}

func TestLineCrossingSplits(t *testing.T) {
	in := lineCrossingTrack()
	out, rep := sanitize(t, homePolicy(t, ""), in)
	if rep.PointsOut != rep.PointsIn {
		t.Fatalf("points %d → %d", rep.PointsIn, rep.PointsOut)
	}
	if rep.InteriorCuts != 1 || !reflect.DeepEqual(rep.ZonesHit, []string{"home"}) {
		t.Errorf("InteriorCuts = %d, ZonesHit = %v", rep.InteriorCuts, rep.ZonesHit)
	}
	split := len(route(LatLon{46.5010, 6.5950}, LatLon{46.5010, 6.5990}))
	for i, pt := range out.Points {
		if pt.NewSegment != (i == split) {
			t.Errorf("point %d NewSegment = %v", i, pt.NewSegment)
		}
	}
}

func TestSensorsStrippedByDefault(t *testing.T) {
	out, rep := sanitize(t, homePolicy(t, ""), sharedStreetTrack())
	for i, pt := range out.Points {
		if pt.HR != nil || pt.Cadence != nil || pt.PowerW != nil || pt.EleM == nil {
			t.Fatalf("point %d sensors not stripped as expected", i)
		}
	}
	if !reflect.DeepEqual(rep.Stripped, []string{"hr", "cadence", "power"}) {
		t.Errorf("Stripped = %v", rep.Stripped)
	}
}

func TestKeepList(t *testing.T) {
	out, rep := sanitize(t, homePolicy(t, `,"keep":["hr"]`), sharedStreetTrack())
	for i, pt := range out.Points {
		if pt.HR == nil || *pt.HR != 140 || pt.Cadence != nil || pt.PowerW != nil || pt.EleM != nil {
			t.Fatalf("point %d sensors not stripped as expected", i)
		}
	}
	if !reflect.DeepEqual(rep.Stripped, []string{"cadence", "power", "elevation"}) {
		t.Errorf("Stripped = %v", rep.Stripped)
	}
}

func TestStartRounding(t *testing.T) {
	in := farTrack(t0)
	in.Points[5].Time = in.Points[4].Time.Add(30 * time.Second) // a pause
	for i := 6; i < len(in.Points); i++ {
		in.Points[i].Time = in.Points[i-1].Time.Add(time.Second)
	}
	out, rep := sanitize(t, homePolicy(t, `,"start_rounding_min":15`), in)
	if want := time.Date(2026, 12, 7, 7, 0, 0, 0, time.UTC); !out.Points[0].Time.Equal(want) {
		t.Errorf("start = %v, want %v", out.Points[0].Time, want)
	}
	if rep.StartShiftS != -822 {
		t.Errorf("StartShiftS = %d", rep.StartShiftS)
	}
	for i := 1; i < len(out.Points); i++ {
		if got, want := out.Points[i].Time.Sub(out.Points[i-1].Time), in.Points[i].Time.Sub(in.Points[i-1].Time); got != want {
			t.Fatalf("gap before point %d = %v, want %v", i, got, want)
		}
	}
}

func TestNothingLeft(t *testing.T) {
	_, _, err := homePolicy(t, "").Sanitize(track(LatLon{46.5005, 6.6005}, LatLon{46.5015, 6.6025}))
	if !errors.Is(err, ErrNothingLeft) {
		t.Errorf("err = %v", err)
	}
}

func TestSinglePointLeft(t *testing.T) {
	in := track(LatLon{46.5005, 6.6005}, LatLon{46.5015, 6.6025})
	in.Points = append(in.Points, walk(in.Points[len(in.Points)-1].Time.Add(time.Second), LatLon{46.5030, 6.6015}).Points...)
	_, _, err := homePolicy(t, "").Sanitize(in)
	if !errors.Is(err, ErrNothingLeft) {
		t.Errorf("err = %v", err)
	}
}

func TestInvalidInput(t *testing.T) {
	outOfOrder := farTrack(t0)
	outOfOrder.Points[3].Time = outOfOrder.Points[1].Time
	badLat := farTrack(t0)
	badLat.Points[2].Lat = 95
	badLon := farTrack(t0)
	badLon.Points[2].Lon = math.NaN()
	noTime := farTrack(t0)
	noTime.Points[0].Time = time.Time{}
	for _, tc := range []struct {
		name string
		in   Activity
		want string
	}{
		{"out of order", outOfOrder, "time"},
		{"lat", badLat, "lat"},
		{"lon", badLon, "lon"},
		{"no time", noTime, "time"},
	} {
		_, rep, err := homePolicy(t, "").Sanitize(tc.in)
		if err == nil || !strings.Contains(err.Error(), tc.want) || errors.Is(err, ErrNothingLeft) {
			t.Errorf("%s: err = %v", tc.name, err)
			continue
		}
		if strings.Contains(err.Error(), "46.55") || strings.Contains(err.Error(), "95") {
			t.Errorf("%s: error quotes a coordinate: %v", tc.name, err)
		}
		if rep.ZonesHit == nil || rep.Stripped == nil {
			t.Errorf("%s: nil report slices", tc.name)
		}
	}
}

// clone deep-copies an activity, pointer fields included.
func clone(a Activity) Activity {
	c := a
	c.Points = make([]Point, len(a.Points))
	for i, pt := range a.Points {
		ele, hr, cad, pw := *pt.EleM, *pt.HR, *pt.Cadence, *pt.PowerW
		pt.EleM, pt.HR, pt.Cadence, pt.PowerW = &ele, &hr, &cad, &pw
		c.Points[i] = pt
	}
	return c
}

func TestDeterministic(t *testing.T) {
	p := homePolicy(t, `,"keep":["hr","elevation"],"start_rounding_min":15`)
	in := overlapFromEdgeTrack()
	before := clone(in)
	out1, rep1 := sanitize(t, p, in)
	out2, rep2 := sanitize(t, p, in)
	if !reflect.DeepEqual(out1, out2) || !reflect.DeepEqual(rep1, rep2) {
		t.Error("two runs differ")
	}
	if !reflect.DeepEqual(in, before) {
		t.Error("input was mutated")
	}
	*out1.Points[0].HR = 1
	if !reflect.DeepEqual(in, before) {
		t.Error("output shares sensor values with the input")
	}
}

func TestNoPointFabricated(t *testing.T) {
	both := `{"zones":[` + homeZone + `,` + workZone + `]}`
	for name, tc := range map[string]struct {
		policy string
		in     Activity
	}{
		"shared street": {`{"zones":[` + homeZone + `],"start_rounding_min":7}`, sharedStreetTrack()},
		"disjoint":      {both, disjointTrack()},
		"overlap edge":  {both, overlapFromEdgeTrack()},
		"meet far out":  {both, meetFarOutTrack()},
		"one way":       {both, oneWayTrack()},
		"home to work":  {both, homeToWorkTrack()},
		"interior":      {both, interiorPassTrack()},
		"line crossing": {both, lineCrossingTrack()},
		"far":           {`{"zones":[` + homeZone + `],"start_rounding_min":60}`, farTrack(t0)},
	} {
		t.Run(name, func(t *testing.T) {
			out, rep, err := policyFor(t, tc.policy).Sanitize(tc.in)
			if err != nil {
				t.Fatal(err)
			}
			checkNoFabrication(t, tc.in, out, rep)
		})
	}
}

// Review focus.

func TestStationaryAndDuplicateFixes(t *testing.T) {
	stop := LatLon{46.5010, 6.6037} // ~50 m outside home, on the outbound leg
	pts := route(homeCentre, stop)
	for range 29 {
		pts = append(pts, stop)
	}
	pts = append(pts, route(stop, LatLon{46.5010, 6.6080})[1:]...)
	pts = append(pts, route(LatLon{46.50104, 6.6080}, LatLon{46.50104, 6.6015})...)
	in := walk(t0, pts...)
	k := len(route(homeCentre, stop)) - 5
	for i := k + 1; i < len(in.Points); i++ { // points k and k+1 share a timestamp
		in.Points[i].Time = in.Points[i].Time.Add(-time.Second)
	}

	out, rep := sanitize(t, homePolicy(t, ""), in)
	if !rep.LoopClosed {
		t.Error("loop not closed")
	}
	n := 0
	for _, pt := range out.Points {
		if pt.LatLon() == stop {
			n++
		}
	}
	if n != 30 {
		t.Errorf("%d stationary points kept, want 30", n)
	}
}

func TestNoZoneTouched(t *testing.T) {
	in := farTrack(t0)
	out, rep := sanitize(t, homePolicy(t, ""), in)
	if len(out.Points) != len(in.Points) {
		t.Fatalf("%d points, want %d", len(out.Points), len(in.Points))
	}
	for i, pt := range out.Points {
		if pt.LatLon() != in.Points[i].LatLon() || !pt.Time.Equal(in.Points[i].Time) || pt.NewSegment {
			t.Fatalf("point %d changed", i)
		}
	}
	if rep.ZonesHit == nil || len(rep.ZonesHit) != 0 || rep.LoopAttempted || rep.HeadTrimmedM != 0 || rep.InteriorCuts != 0 {
		t.Errorf("report = %+v", rep)
	}
	if rep.DurationInS != rep.DurationOutS || rep.DistanceInM != rep.DistanceOutM || rep.DistanceInM < 2000 {
		t.Errorf("report = %+v", rep)
	}
}

func TestOverlappingZones(t *testing.T) {
	p := policyFor(t, `{"zones":[`+homeZone+`,`+overlapZone+`]}`)
	in := track(LatLon{46.5015, 6.6020}, LatLon{46.5015, 6.6100}, LatLon{46.5035, 6.6100}, LatLon{46.5035, 6.6045})
	_, rep := sanitize(t, p, in)
	if !rep.LoopAttempted {
		t.Error("loop not attempted")
	}
	if !reflect.DeepEqual(rep.ZonesHit, []string{"home", "overlap"}) {
		t.Errorf("ZonesHit = %v", rep.ZonesHit)
	}
}

func TestLongActivityIsFast(t *testing.T) {
	if testing.Short() {
		t.Skip("long activity")
	}
	far := 6.6015 + 55000/76600.0 // ~55 km east
	in := track(homeCentre, LatLon{46.5010, far}, LatLon{46.50104, far}, LatLon{46.50104, 6.6015})
	if len(in.Points) < 36000 {
		t.Fatalf("only %d points", len(in.Points))
	}
	p := homePolicy(t, `,"max_extra_trim_m":5000`)
	start := time.Now()
	_, rep, err := p.Sanitize(in)
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Errorf("Sanitize took %v", d)
	}
	if err != nil || !rep.LoopClosed {
		t.Errorf("err = %v, closed = %v", err, rep.LoopClosed)
	}
}

// TestAntimeridianZoneCannotLoad is the regression for a derived zone that
// straddled ±180°: its polygon was built and checked in an unwrapped frame,
// so fixes 745 m from the protected point, just across the meridian, were
// exported. Such a policy must now fail to load, so the track never reaches
// Sanitize; the same scenario moved clear of the meridian is cut.
func TestAntimeridianZoneCannotLoad(t *testing.T) {
	const zone = `{"salt":"s","zones":[{"name":"home","around":{"lat":-16.8,"lon":%s},"radius_m":2000}]}`
	_, err := LoadPolicy(strings.NewReader(strings.Replace(zone, "%s", "179.995", 1)))
	if err == nil || !strings.Contains(err.Error(), "zones[0].around") {
		t.Fatalf("err = %v, want a zones[0].around load error", err)
	}

	// Mirror: protected point 0.105° west of where it was, fixes likewise.
	p := policyFor(t, strings.Replace(zone, "%s", "179.890", 1))
	in := walk(t0, LatLon{-16.8, 179.897}, LatLon{-16.8, 179.898}, LatLon{-16.8, 179.899},
		LatLon{-16.8, 179.95}, LatLon{-16.8, 179.951})
	out, rep := sanitize(t, p, in)
	if len(rep.ZonesHit) != 1 || rep.ZonesHit[0] != "home" {
		t.Errorf("zones_hit = %v, want [home]", rep.ZonesHit)
	}
	for _, pt := range out.Points {
		if pt.Lon < 179.9 {
			t.Errorf("fix inside the zone exported: lon %v", pt.Lon)
		}
	}
}
