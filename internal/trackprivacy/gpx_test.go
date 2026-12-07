package trackprivacy

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
	"testing"
	"time"
)

func ptrTo[T any](v T) *T { return &v }

// goldenActivity is a 4-point, 2-segment activity; only the first point
// carries sensor values.
func goldenActivity() Activity {
	return Activity{
		Sport: "running",
		Points: []Point{
			{Time: t0, Lat: 46.5010, Lon: 6.6015, EleM: ptrTo(412.34), HR: ptrTo(150), Cadence: ptrTo(88), PowerW: ptrTo(210)},
			{Time: t0.Add(10 * time.Second), Lat: 46.5011234, Lon: 6.6016789},
			{Time: t0.Add(20 * time.Second), Lat: 46.5020, Lon: 6.6030, NewSegment: true},
			{Time: t0.Add(30 * time.Second), Lat: -33.8688197, Lon: -151.2092955},
		},
	}
}

func writeGPX(t *testing.T, a Activity) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := WriteGPX(&buf, a); err != nil {
		t.Fatalf("WriteGPX: %v", err)
	}
	return buf.Bytes()
}

func readGPX(t *testing.T, b []byte) Activity {
	t.Helper()
	a, err := ReadGPX(bytes.NewReader(b))
	if err != nil {
		t.Fatalf("ReadGPX: %v", err)
	}
	return a
}

func TestWriteGPXGolden(t *testing.T) {
	got := writeGPX(t, goldenActivity())
	want, err := os.ReadFile("testdata/golden.gpx")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("output differs from testdata/golden.gpx\n--- got\n%s\n--- want\n%s", got, want)
	}
	if again := writeGPX(t, goldenActivity()); !bytes.Equal(got, again) {
		t.Error("two writes of the same activity differ")
	}
}

func TestWriteGPXOmitsAbsent(t *testing.T) {
	a := goldenActivity()
	a.Sport = ""
	for i := range a.Points {
		a.Points[i].EleM, a.Points[i].HR, a.Points[i].Cadence, a.Points[i].PowerW = nil, nil, nil, nil
	}
	out := string(writeGPX(t, a))
	for _, s := range []string{"extensions", "<ele>", "<name>", "<type>", "metadata", "hr", "cad", "power"} {
		if strings.Contains(out, s) {
			t.Errorf("output contains %q:\n%s", s, out)
		}
	}
}

func TestWriteGPXEscapes(t *testing.T) {
	a := goldenActivity()
	a.Name = "a<b&c"
	a.Sport = `"x'>`
	out := writeGPX(t, a)
	dec := xml.NewDecoder(bytes.NewReader(out))
	for {
		_, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatalf("output is not well-formed XML: %v\n%s", err, out)
		}
	}
	got := readGPX(t, out)
	if got.Name != a.Name || got.Sport != a.Sport {
		t.Errorf("Name, Sport = %q, %q; want %q, %q", got.Name, got.Sport, a.Name, a.Sport)
	}
}

func TestRoundTrip(t *testing.T) {
	a := goldenActivity()
	a.Name = "Morning run"
	a.Points[1].Time = a.Points[1].Time.Add(700 * time.Millisecond)
	a.Points[2].EleM = ptrTo(-3.0)
	a.Points[3].HR = ptrTo(171)
	got := readGPX(t, writeGPX(t, a))
	if got.Name != a.Name || got.Sport != a.Sport {
		t.Errorf("Name, Sport = %q, %q; want %q, %q", got.Name, got.Sport, a.Name, a.Sport)
	}
	if len(got.Points) != len(a.Points) {
		t.Fatalf("got %d points, want %d", len(got.Points), len(a.Points))
	}
	for i := range a.Points {
		if d := pointDiff(a.Points[i], got.Points[i]); d != "" {
			t.Errorf("point %d: %s", i, d)
		}
	}
}

// pointDiff compares a written point with its read-back: times to the second,
// positions within 1e-7°, elevation within 0.05 m, the rest exactly.
func pointDiff(want, got Point) string {
	switch {
	case !got.Time.Equal(want.Time.Truncate(time.Second)) || got.Time.Location() != time.UTC:
		return fmt.Sprintf("time %v, want %v UTC", got.Time, want.Time.Truncate(time.Second))
	case math.Abs(got.Lat-want.Lat) > 1e-7 || math.Abs(got.Lon-want.Lon) > 1e-7:
		return fmt.Sprintf("position %v,%v, want %v,%v", got.Lat, got.Lon, want.Lat, want.Lon)
	case got.NewSegment != want.NewSegment:
		return fmt.Sprintf("NewSegment %v, want %v", got.NewSegment, want.NewSegment)
	case !floatPtrNear(got.EleM, want.EleM, 0.05):
		return "elevation differs"
	case !intPtrEqual(got.HR, want.HR) || !intPtrEqual(got.Cadence, want.Cadence) || !intPtrEqual(got.PowerW, want.PowerW):
		return "sensor values differ"
	}
	return ""
}

func floatPtrNear(a, b *float64, tol float64) bool {
	if a == nil || b == nil {
		return a == b
	}
	return math.Abs(*a-*b) <= tol
}

func intPtrEqual(a, b *int) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func TestReadThirdParty(t *testing.T) {
	f, err := os.Open("testdata/thirdparty.gpx")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	a, err := ReadGPX(f)
	if err != nil {
		t.Fatalf("ReadGPX: %v", err)
	}
	if a.Name != "Morning Run" || a.Sport != "running" {
		t.Errorf("Name, Sport = %q, %q; want the first track's", a.Name, a.Sport)
	}
	want := []Point{
		{Time: time.Date(2026, 12, 7, 7, 13, 42, 500e6, time.UTC), Lat: 46.501, Lon: 6.6015, EleM: ptrTo(412.0), HR: ptrTo(140), Cadence: ptrTo(85)},
		{Time: time.Date(2026, 12, 7, 7, 13, 52, 0, time.UTC), Lat: 46.5011, Lon: 6.6016},
		{Time: time.Date(2026, 12, 7, 7, 20, 0, 0, time.UTC), Lat: 46.502, Lon: 6.603, HR: ptrTo(145), PowerW: ptrTo(230), NewSegment: true},
		{Time: time.Date(2026, 12, 7, 7, 20, 10, 250e6, time.UTC), Lat: 46.5021, Lon: 6.6031},
	}
	if len(a.Points) != len(want) {
		t.Fatalf("got %d points, want %d", len(a.Points), len(want))
	}
	for i := range want {
		if !a.Points[i].Time.Equal(want[i].Time) || a.Points[i].Time.Location() != time.UTC {
			t.Errorf("point %d: time %v, want %v", i, a.Points[i].Time, want[i].Time)
		}
		want[i].Time = want[i].Time.Truncate(time.Second)
		a.Points[i].Time = a.Points[i].Time.Truncate(time.Second)
		if d := pointDiff(want[i], a.Points[i]); d != "" {
			t.Errorf("point %d: %s", i, d)
		}
	}
}

func TestReadErrors(t *testing.T) {
	const head = `<gpx version="1.1" xmlns="http://www.topografix.com/GPX/1/1"><trk><trkseg>`
	const tail = `</trkseg></trk></gpx>`
	cases := []struct{ name, in, want string }{
		{"no time", head + `<trkpt lat="1" lon="2"><ele>3</ele></trkpt>` + tail, "time"},
		{"bad time", head + `<trkpt lat="1" lon="2"><time>yesterday</time></trkpt>` + tail, "time"},
		{"bad lat", head + `<trkpt lat="x" lon="2"><time>2026-12-07T07:00:00Z</time></trkpt>` + tail, "lat"},
		{"missing lon", head + `<trkpt lat="1"><time>2026-12-07T07:00:00Z</time></trkpt>` + tail, "lon"},
		{"bad hr", head + `<trkpt lat="1" lon="2"><time>2026-12-07T07:00:00Z</time><extensions><hr>fast</hr></extensions></trkpt>` + tail, "hr"},
		{"not gpx", `<kml><Document/></kml>`, "GPX"},
		{"malformed", `<gpx><trk>`, ""},
		{"empty", ``, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ReadGPX(strings.NewReader(c.in))
			if err == nil {
				t.Fatal("ReadGPX succeeded, want an error")
			}
			if !strings.Contains(err.Error(), c.want) {
				t.Errorf("error %q does not mention %q", err, c.want)
			}
		})
	}
}
