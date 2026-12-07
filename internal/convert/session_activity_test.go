package convert

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/lmgarret/polar-flow-mcp/internal/flow/gen"
)

// activityDetails builds a one-exercise details response (exercise 2, sport 1
// RUNNING) starting 2026-06-02T09:00:00 local. periodData is the JSON of the
// period tree ("null" for none); samples is the inner body of the exercise's
// sample block.
func activityDetails(t *testing.T, periodData, samples string) *gen.SessionDetails {
	t.Helper()
	return decodeDetails(t, fmt.Sprintf(`{"id":1,
		"exercises":{"2":{"id":2,"sport":{"id":1},"sportParent":"RUNNING",
			"startTime":"2026-06-02T09:00:00.000","duration":"PT2S"}},
		"periodData":%s,
		"samples":{"2":{%s}}}`, periodData, samples))
}

// periodTree is a TRAINING_SESSION → EXERCISE tree whose EXERCISE starts at
// the exercise's start with the given offset field (empty = none).
func periodTree(offsetField string) string {
	stamp := func(local string) string {
		if offsetField == "" {
			return fmt.Sprintf(`{"localDateTime":%q}`, local)
		}
		return fmt.Sprintf(`{"localDateTime":%q,%s}`, local, offsetField)
	}
	return fmt.Sprintf(`{"type":"TRAINING_SESSION","startTime":%s,"subperiods":[
		{"type":"EXERCISE","startTime":%s,"endTime":%s,"subperiods":[]}]}`,
		stamp("2026-06-02T08:59:59.990Z"), stamp("2026-06-02T09:00:00.000Z"), stamp("2026-06-02T09:00:02.000Z"))
}

const (
	utcPlus2   = `"timezoneOffsetInMilliseconds":7200000`
	threeFixes = `"COORDINATE":{"samples":[
		{"latitude":46.5,"longitude":6.6,"altitude":372.5,"time":"PT0S"},
		{"latitude":46.5001,"longitude":6.6001,"altitude":null,"time":"PT1S"},
		{"latitude":46.5002,"longitude":6.6002,"altitude":374,"time":"PT2S"}]}`
	hr120to122 = `"HEART_RATE":{"samples":{"interval":"PT1S","values":[120,121,122]}}`
)

func TestSessionActivityBasic(t *testing.T) {
	d := activityDetails(t, periodTree(utcPlus2), threeFixes)
	a, err := SessionActivity(d, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Points) != 3 {
		t.Fatalf("points = %d, want all 3", len(a.Points))
	}
	if thin, _ := FromWireSessionTrack(d, 1, 2, 2); len(thin.Points) != 2 {
		t.Fatalf("fixture not thinned by FromWireSessionTrack: %d points", len(thin.Points))
	}
	want0 := time.Date(2026, 6, 2, 7, 0, 0, 0, time.UTC)
	if p := a.Points[0]; !p.Time.Equal(want0) || p.Time.Location() != time.UTC {
		t.Errorf("point 0 time = %v, want %v", p.Time, want0)
	}
	if got := a.Points[2].Time; !got.Equal(want0.Add(2 * time.Second)) {
		t.Errorf("point 2 time = %v, want 2 s after the start", got)
	}
	for i, p := range a.Points {
		if p.NewSegment {
			t.Errorf("point %d starts a new segment", i)
		}
	}
}

// Without an ALTITUDE series, elevation is each fix's GPS altitude (null stays
// null).
func TestSessionActivityPositionsCopied(t *testing.T) {
	a, err := SessionActivity(activityDetails(t, periodTree(utcPlus2), threeFixes), 2)
	if err != nil {
		t.Fatal(err)
	}
	p0, p1, p2 := a.Points[0], a.Points[1], a.Points[2]
	if p0.Lat != 46.5 || p0.Lon != 6.6 || p0.EleM == nil || *p0.EleM != 372.5 {
		t.Errorf("point 0 = %+v, want 46.5/6.6 at 372.5 m", p0)
	}
	if p1.Lat != 46.5001 || p1.Lon != 6.6001 || p1.EleM != nil {
		t.Errorf("point 1 = %+v, want 46.5001/6.6001 without elevation", p1)
	}
	if p2.EleM == nil || *p2.EleM != 374 {
		t.Errorf("point 2 elevation = %v, want 374", p2.EleM)
	}
}

// The barometric ALTITUDE series wins over the fix's GPS altitude, joined to
// the nearest sample. Past the end of the series, or on a null reading, the
// fix's own altitude is used; with neither, nil.
func TestSessionActivityElevationFromAltitudeSeries(t *testing.T) {
	d := activityDetails(t, periodTree(utcPlus2), `"COORDINATE":{"samples":[
		{"latitude":46.5,"longitude":6.6,"altitude":372.5,"time":"PT0.3S"},
		{"latitude":46.5001,"longitude":6.6001,"altitude":373,"time":"PT1S"},
		{"latitude":46.5002,"longitude":6.6002,"altitude":380,"time":"PT2S"},
		{"latitude":46.5003,"longitude":6.6003,"altitude":381,"time":"PT3S"},
		{"latitude":46.5004,"longitude":6.6004,"altitude":null,"time":"PT4S"}]},
		"ALTITUDE":{"samples":{"interval":"PT1S","values":[370.1,null,370.3]}}`)
	a, err := SessionActivity(d, 2)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		at   string
		want *float64
	}{
		{"0.3 s: series sample at 0 s, not the fix's 372.5", ptrFloat(370.1)},
		{"1 s: null reading, the fix's altitude", ptrFloat(373)},
		{"2 s: series sample, not the fix's 380", ptrFloat(370.3)},
		{"3 s: past the end, the fix's altitude", ptrFloat(381)},
		{"4 s: past the end, fix without altitude", nil},
	}
	for i, c := range cases {
		got := a.Points[i].EleM
		if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Errorf("%s: elevation = %s, want %s", c.at, floatStr(got), floatStr(c.want))
		}
	}
}

func ptrFloat(v float64) *float64 { return &v }

func floatStr(v *float64) string {
	if v == nil {
		return "nil"
	}
	return fmt.Sprint(*v)
}

func TestSessionActivitySubSecondFixTimes(t *testing.T) {
	d := activityDetails(t, periodTree(utcPlus2), `"COORDINATE":{"samples":[
		{"latitude":46.5,"longitude":6.6,"time":"PT4.013S"},
		{"latitude":46.5001,"longitude":6.6001,"time":"PT1H1M23.5S"}]}`)
	a, err := SessionActivity(d, 2)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 6, 2, 7, 0, 0, 0, time.UTC)
	if got, want := a.Points[0].Time, start.Add(4013*time.Millisecond); !got.Equal(want) {
		t.Errorf("point 0 time = %v, want %v (sub-second offset kept)", got, want)
	}
	if got, want := a.Points[1].Time, start.Add(time.Hour+time.Minute+23500*time.Millisecond); !got.Equal(want) {
		t.Errorf("point 1 time = %v, want %v", got, want)
	}
}

func TestSessionActivitySensorsJoinedByTime(t *testing.T) {
	d := activityDetails(t, periodTree(utcPlus2), threeFixes+`,`+hr120to122+`,
		"CADENCE":{"samples":{"interval":"PT1S","values":[80,81,82]}},
		"POWER":{"samples":{"interval":"PT1S","values":[200,210.6,220]}}`)
	a, err := SessionActivity(d, 2)
	if err != nil {
		t.Fatal(err)
	}
	for i, p := range a.Points {
		if p.HR == nil || *p.HR != 120+i {
			t.Errorf("point %d HR = %v, want %d", i, p.HR, 120+i)
		}
		if p.Cadence == nil || *p.Cadence != 80+i {
			t.Errorf("point %d cadence = %v, want %d", i, p.Cadence, 80+i)
		}
	}
	for i, want := range []int{200, 211, 220} {
		if p := a.Points[i]; p.PowerW == nil || *p.PowerW != want {
			t.Errorf("point %d power = %v, want %d", i, p.PowerW, want)
		}
	}
}

// A fix between two samples takes the nearer one; a fix further than half the
// recording interval from any sample, or on a null reading, gets nothing.
func TestSessionActivitySensorNearestSample(t *testing.T) {
	d := activityDetails(t, periodTree(utcPlus2), `"COORDINATE":{"samples":[
		{"latitude":46.5,"longitude":6.6,"time":"PT6.2S"},
		{"latitude":46.5001,"longitude":6.6001,"time":"PT8.6S"},
		{"latitude":46.5002,"longitude":6.6002,"time":"PT12.6S"},
		{"latitude":46.5003,"longitude":6.6003,"time":"PT0.4S"}]},
		"HEART_RATE":{"samples":{"interval":"PT5S","values":[null,130,140]}}`)
	a, err := SessionActivity(d, 2)
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		at   string
		want *int
	}{
		{"6.2 s → sample at 5 s", ptrInt(130)},
		{"8.6 s → sample at 10 s", ptrInt(140)},
		{"12.6 s → past 10 s + 2.5 s", nil},
		{"0.4 s → null reading at 0 s", nil},
	}
	for i, c := range cases {
		got := a.Points[i].HR
		if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Errorf("%s: HR = %v, want %v", c.at, got, c.want)
		}
	}
}

func ptrInt(v int) *int { return &v }

func TestSessionActivitySport(t *testing.T) {
	a, err := SessionActivity(activityDetails(t, periodTree(utcPlus2), threeFixes), 2)
	if err != nil {
		t.Fatal(err)
	}
	if want := SportCategory("RUNNING", 1); a.Sport != want {
		t.Errorf("sport = %q, want %q", a.Sport, want)
	}
}

func TestSessionActivityInvalidFixSkipped(t *testing.T) {
	d := activityDetails(t, periodTree(utcPlus2), `"COORDINATE":{"samples":[
		{"latitude":46.5,"longitude":6.6,"time":"PT0S"},
		{"latitude":91,"longitude":6.6,"time":"PT1S"},
		{"latitude":46.5002,"longitude":181,"time":"PT2S"},
		{"latitude":46.5003,"longitude":6.6003,"time":"PT3S"}]},`+hr120to122)
	a, err := SessionActivity(d, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Points) != 2 || a.Points[0].Lat != 46.5 || a.Points[1].Lat != 46.5003 {
		t.Fatalf("points = %+v, want the two valid fixes", a.Points)
	}
	if a.Points[1].HR != nil {
		t.Errorf("fix at 3 s HR = %d, want nil (the series ends at 2 s)", *a.Points[1].HR)
	}
}

func TestSessionActivityNoTrack(t *testing.T) {
	cases := map[string]string{
		"null coordinate": `"COORDINATE":null,` + hr120to122,
		"absent":          hr120to122,
		"empty":           `"COORDINATE":{"samples":[]}`,
		"no valid fix":    `"COORDINATE":{"samples":[{"latitude":95,"longitude":6.6,"time":"PT0S"}]}`,
	}
	for name, samples := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := SessionActivity(activityDetails(t, periodTree(utcPlus2), samples), 2)
			if !errors.Is(err, ErrNoTrack) {
				t.Errorf("err = %v, want ErrNoTrack", err)
			}
		})
	}
	if _, err := SessionActivity(activityDetails(t, periodTree(utcPlus2), threeFixes), 3); !errors.Is(err, ErrNoTrack) {
		t.Errorf("unknown exercise: err = %v, want ErrNoTrack", err)
	}
	if _, err := SessionActivity(nil, 2); !errors.Is(err, ErrNoTrack) {
		t.Errorf("nil details: err = %v, want ErrNoTrack", err)
	}
}

func TestSessionActivityNoOffset(t *testing.T) {
	otherExercise := `{"type":"TRAINING_SESSION","subperiods":[{"type":"EXERCISE",
		"startTime":{"localDateTime":"2026-06-02T10:00:00.000Z","timezoneOffsetInMilliseconds":7200000}}]}`
	cases := map[string]string{
		"no period tree":             "null",
		"offset absent":              periodTree(""),
		"no EXERCISE at the start":   otherExercise,
		"offset only on the session": `{"type":"TRAINING_SESSION","startTime":{"localDateTime":"2026-06-02T09:00:00.000Z",` + utcPlus2 + `}}`,
	}
	for name, tree := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := SessionActivity(activityDetails(t, tree, threeFixes), 2)
			if !errors.Is(err, ErrNoUTCOffset) {
				t.Errorf("err = %v, want ErrNoUTCOffset", err)
			}
		})
	}
}

// Multi-sport: each exercise takes the offset of the EXERCISE node starting
// with it.
func TestSessionActivityMultiSportOffset(t *testing.T) {
	d := decodeDetails(t, `{"exercises":{
		"2":{"id":2,"sport":{"id":1},"startTime":"2026-06-02T09:00:00"},
		"3":{"id":3,"sport":{"id":2},"startTime":"2026-06-02T10:00:00.250"}},
		"periodData":{"type":"TRAINING_SESSION","subperiods":[
			{"type":"EXERCISE","startTime":{"localDateTime":"2026-06-02T09:00:00.000Z","timezoneOffsetInMilliseconds":7200000}},
			{"type":"EXERCISE","startTime":{"localDateTime":"2026-06-02T10:00:00.250Z","timezoneOffsetInMilliseconds":-18000000}}]},
		"samples":{
			"2":{"COORDINATE":{"samples":[{"latitude":1,"longitude":1,"time":"PT0S"}]}},
			"3":{"COORDINATE":{"samples":[{"latitude":1,"longitude":1,"time":"PT0S"}]}}}}`)
	a, err := SessionActivity(d, 3)
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 6, 2, 15, 0, 0, 250e6, time.UTC); !a.Points[0].Time.Equal(want) {
		t.Errorf("exercise 3 start = %v, want %v (UTC-5)", a.Points[0].Time, want)
	}
}

// Review focus: series of different lengths than the track.
func TestSessionActivityRaggedSensors(t *testing.T) {
	d := activityDetails(t, periodTree(utcPlus2), `"COORDINATE":{"samples":[
		{"latitude":46.5,"longitude":6.6,"time":"PT0S"},
		{"latitude":46.5001,"longitude":6.6001,"time":"PT1S"},
		{"latitude":46.5002,"longitude":6.6002,"time":"PT2S"},
		{"latitude":46.5003,"longitude":6.6003,"time":"PT3S"}]},
		"HEART_RATE":{"samples":{"interval":"PT1S","values":[120,121]}},
		"POWER":null,
		"CADENCE":{"samples":{"interval":"PT1S","values":[80,81,82,83,84,85,86]}}`)
	a, err := SessionActivity(d, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Points) != 4 {
		t.Fatalf("points = %d, want 4", len(a.Points))
	}
	for i, p := range a.Points {
		if i < 2 && (p.HR == nil || *p.HR != 120+i) {
			t.Errorf("point %d HR = %v, want %d", i, p.HR, 120+i)
		}
		if i >= 2 && p.HR != nil {
			t.Errorf("point %d HR = %d, want nil past the end of the series", i, *p.HR)
		}
		if p.PowerW != nil {
			t.Errorf("point %d power = %d, want nil", i, *p.PowerW)
		}
		if p.Cadence == nil || *p.Cadence != 80+i {
			t.Errorf("point %d cadence = %v, want %d", i, p.Cadence, 80+i)
		}
	}
}

// The cached device fixture maps end to end: UTC+1, 121 fixes.
func TestSessionActivityFixture(t *testing.T) {
	a, err := SessionActivity(loadDetailsFixture(t), 9000000101)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Points) != 121 {
		t.Fatalf("points = %d, want 121", len(a.Points))
	}
	// 17:20:00.708 local (UTC+1) + PT4.013S.
	if want := time.Date(2026, 1, 15, 16, 20, 4, 721e6, time.UTC); !a.Points[0].Time.Equal(want) {
		t.Errorf("point 0 time = %v, want %v", a.Points[0].Time, want)
	}
	if a.Points[0].HR == nil {
		t.Error("point 0 has no HR although the fixture records HR at PT5S")
	}
}
