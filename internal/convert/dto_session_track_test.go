package convert

import (
	"math"
	"testing"

	"github.com/go-faster/jx"

	"github.com/lmgarret/polar-flow-mcp/internal/flow/gen"
)

// SessionTrack is read off the cached details fixture: the GPS fixes there are
// synthetic, evenly spaced one minute apart from PT4.013S.
//
//nolint:gocyclo // one sequential scenario
func TestFromWireSessionTrack(t *testing.T) {
	d := loadDetailsFixture(t)
	tr, ok := FromWireSessionTrack(d, 9000000001, 9000000101, 0)
	if !ok {
		t.Fatal("no track reported for a GPS exercise")
	}
	if tr.PointCount != 121 || tr.ReturnedPoints != 121 || len(tr.Points) != 121 {
		t.Fatalf("points = %d (returned %d), want all 121", tr.PointCount, tr.ReturnedPoints)
	}
	if tr.Start != "2026-01-15T17:20:00" {
		t.Errorf("start = %q, want the exercise start to the second", tr.Start)
	}
	if tr.DurationS == nil || *tr.DurationS != 3683 {
		t.Errorf("duration_s = %v, want 3683", tr.DurationS)
	}
	first := tr.Points[0]
	if first.TS != 4 || first.Lat != 48.838001 || first.Lon != 2.440151 || first.AltitudeM == nil || *first.AltitudeM != 66.1 {
		t.Errorf("point 0 = %+v, want t 4 s at 48.838001/2.440151, 66.1 m", first)
	}
	if last := tr.Points[120]; last.TS != 3658 || last.Lat != 48.842225 {
		t.Errorf("last point = %+v, want t 3658 s (PT1H58.013S, rounded)", last)
	}
	if tr.DistanceM <= 0 {
		t.Errorf("distance_m = %v, want the haversine cumulation of the fixes", tr.DistanceM)
	}

	thin, _ := FromWireSessionTrack(d, 9000000001, 9000000101, 3)
	if thin.PointCount != 121 || thin.ReturnedPoints != 3 || len(thin.Points) != 3 {
		t.Fatalf("max 3: counts %d/%d", thin.PointCount, thin.ReturnedPoints)
	}
	for i, want := range []int{0, 60, 120} {
		if thin.Points[i].TS != tr.Points[want].TS || thin.Points[i].Lat != tr.Points[want].Lat {
			t.Fatalf("max 3: point %d = %+v, want fix %d", i, thin.Points[i], want)
		}
	}
}

func decodeDetails(t *testing.T, body string) *gen.SessionDetails {
	t.Helper()
	var d gen.SessionDetails
	if err := d.Decode(jx.DecodeStr(body)); err != nil {
		t.Fatal(err)
	}
	return &d
}

func TestFromWireSessionTrackEdges(t *testing.T) {
	noCoordinate := decodeDetails(t, `{"id":1,"exercises":{"2":{"id":2}},
		"samples":{"2":{"HEART_RATE":{"samples":{"interval":"PT1S","values":[120]}},"COORDINATE":null}}}`)
	if _, ok := FromWireSessionTrack(noCoordinate, 1, 2, 0); ok {
		t.Error("a block without COORDINATE reported a track")
	}
	empty := decodeDetails(t, `{"exercises":{"2":{"id":2}},"samples":{"2":{"COORDINATE":{"samples":[]}}}}`)
	if _, ok := FromWireSessionTrack(empty, 1, 2, 0); ok {
		t.Error("an empty COORDINATE reported a track")
	}

	// altitude null stays null.
	plain := decodeDetails(t, `{"exercises":{"2":{"id":2}},"samples":{"2":{"COORDINATE":{"samples":[
		{"latitude":45,"longitude":6,"altitude":null,"time":"PT0S"},
		{"latitude":45.001,"longitude":6,"altitude":1200.5,"time":"PT10S"}]}}}}`)
	tr, ok := FromWireSessionTrack(plain, 1, 2, 0)
	if !ok || len(tr.Points) != 2 {
		t.Fatalf("track = %+v (ok %v), want 2 points", tr, ok)
	}
	if tr.Points[0].AltitudeM != nil {
		t.Error("null altitude must stay null")
	}
	if tr.Start != "" || tr.DurationS != nil {
		t.Errorf("start/duration = %q/%v, want empty when the wire has none", tr.Start, tr.DurationS)
	}
	if math.Abs(tr.DistanceM-HaversineM(45, 6, 45.001, 6)) > 1e-6 {
		t.Errorf("distance_m = %v, want one haversine leg", tr.DistanceM)
	}
}

// A single bad fix is skipped instead of hiding the whole track.
func TestFromWireSessionTrackSkipsBadFix(t *testing.T) {
	d := decodeDetails(t, `{"exercises":{"2":{"id":2}},"samples":{"2":{"COORDINATE":{"samples":[
		{"latitude":45,"longitude":6,"altitude":null,"time":"PT0S"},
		{"latitude":999,"longitude":6,"altitude":null,"time":"PT10S"},
		{"latitude":45.002,"longitude":6,"altitude":null,"time":"PT20S"}]}}}}`)
	tr, ok := FromWireSessionTrack(d, 1, 2, 0)
	if !ok || len(tr.Points) != 2 || tr.PointCount != 2 {
		t.Fatalf("track = %+v (ok %v), want the 2 valid fixes", tr, ok)
	}
	if tr.Points[1].TS != 20 {
		t.Errorf("second kept fix t = %d, want 20 s", tr.Points[1].TS)
	}
	if math.Abs(tr.DistanceM-HaversineM(45, 6, 45.002, 6)) > 1e-6 {
		t.Errorf("distance_m = %v, want the leg between the kept fixes", tr.DistanceM)
	}
}
