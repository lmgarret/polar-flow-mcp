package mcp

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lmgarret/polar-flow-mcp/internal/exportstore"
	"github.com/lmgarret/polar-flow-mcp/internal/flow"
	"github.com/lmgarret/polar-flow-mcp/internal/trackprivacy"
)

// homeStripPolicy has one explicit zone, "home": a thin strip from the
// fixture track's first fix (48.838001, 2.440151) to its last
// (48.842225, 2.43466), so the start, the end and the laps' passes through
// the strip are cut while most of the track stays.
const homeStripPolicy = `{"zones": [{"name": "home", "polygon": [
	[48.8376, 2.4404], [48.8383, 2.4407], [48.8425, 2.4350], [48.8420, 2.4342]]}]}`

// wholeTrackPolicy's zone covers the fixture track's whole bounding box.
const wholeTrackPolicy = `{"zones": [{"name": "everywhere", "polygon": [
	[48.83, 2.43], [48.85, 2.43], [48.85, 2.45], [48.83, 2.45]]}]}`

// aroundPolicy derives its zone from a centre and radius; the literals are
// distinctive so a leak into the result is easy to spot.
const (
	aroundLat    = "48.838173"
	aroundLon    = "2.440119"
	aroundPolicy = `{"salt": "test-salt", "zones": [{"name": "home",
		"around": {"lat": ` + aroundLat + `, "lon": ` + aroundLon + `}, "radius_m": 150}]}`
)

const fixtureSessionID = 9000000001

var exportDownloadURL = regexp.MustCompile(`^https://polar\.example\.com/exports/([A-Za-z0-9_-]{43})/session-9000000001\.gpx$`)

func loadTestPolicy(t *testing.T, js string) *trackprivacy.Policy {
	t.Helper()
	p, err := trackprivacy.LoadPolicy(strings.NewReader(js))
	if err != nil {
		t.Fatalf("LoadPolicy: %v", err)
	}
	return p
}

func newExportDeps(t *testing.T, policyJSON, baseURL, dir string) ExportDeps {
	t.Helper()
	return ExportDeps{
		Policy:  loadTestPolicy(t, policyJSON),
		Store:   exportstore.New(10*time.Minute, time.Now),
		BaseURL: baseURL,
		Dir:     dir,
	}
}

// exportFixtureFlow serves the device-recorded details fixture.
func exportFixtureFlow(t *testing.T) *fakeFlow {
	t.Helper()
	ff := newFakeFlow(t)
	ff.on("GET", detailsPath, 200, "application/json", detailsFixture(t))
	return ff
}

type exportPayload struct {
	Type       string `json:"type"`
	SessionID  int64  `json:"session_id"`
	ExerciseID int64  `json:"exercise_id"`
	File       struct {
		Name        string  `json:"name"`
		MIMEType    string  `json:"mime_type"`
		SizeBytes   int     `json:"size_bytes"`
		SHA256      string  `json:"sha256"`
		ExpiresAt   string  `json:"expires_at"`
		DownloadURL *string `json:"download_url"`
		Path        *string `json:"path"`
	} `json:"file"`
	Report trackprivacy.Report `json:"report"`
}

// callExport runs the handler and decodes the structured payload of a
// successful result.
func callExport(t *testing.T, ff *fakeFlow, d ExportDeps, args map[string]any) (exportPayload, string) {
	t.Helper()
	res := callTool(t, ExportTrainingSessionGPXHandler(ff.client(), d), args)
	text := resultText(res)
	if res.IsError {
		t.Fatalf("export failed: %s", text)
	}
	b, err := json.Marshal(res.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var p exportPayload
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatalf("structured content is not the payload: %v\n%s", err, b)
	}
	return p, text
}

// callExportError runs the handler and returns the text of its tool error.
func callExportError(t *testing.T, ff *fakeFlow, d ExportDeps, args map[string]any) string {
	t.Helper()
	res := callTool(t, ExportTrainingSessionGPXHandler(ff.client(), d), args)
	if !res.IsError {
		t.Fatalf("want a tool error, got: %s", resultText(res))
	}
	return resultText(res)
}

// storedEntry returns the store entry behind a download URL.
func storedEntry(t *testing.T, d ExportDeps, url string) exportstore.Entry {
	t.Helper()
	m := exportDownloadURL.FindStringSubmatch(url)
	if m == nil {
		t.Fatalf("download_url = %q, want https://polar.example.com/exports/<43-char id>/session-%d.gpx", url, fixtureSessionID)
	}
	e, ok := d.Store.Get(m[1])
	if !ok {
		t.Fatalf("download id of %q is not in the store", url)
	}
	return e
}

func sessionArgs() map[string]any { return map[string]any{"session_id": float64(fixtureSessionID)} }

func TestExportValidation(t *testing.T) {
	mk := func(c *flow.Client) toolHandler {
		return ExportTrainingSessionGPXHandler(c, ExportDeps{
			Policy:  loadTestPolicy(t, homeStripPolicy),
			Store:   exportstore.New(time.Minute, time.Now),
			BaseURL: "https://polar.example.com",
		})
	}
	runValidationCases(t, mk, []validationCase{
		{"missing session_id", map[string]any{}, "session_id is required"},
		{"string session_id", map[string]any{"session_id": "9000000001"}, "session_id must be"},
		{"zero session_id", map[string]any{"session_id": float64(0)}, "session_id must be"},
		{"negative session_id", map[string]any{"session_id": float64(-3)}, "session_id must be"},
		{"fractional session_id", map[string]any{"session_id": 1.5}, "session_id must be"},
		{"zero exercise_id", map[string]any{"session_id": float64(1), "exercise_id": float64(0)}, "exercise_id must be between 1"},
		{"string exercise_id", map[string]any{"session_id": float64(1), "exercise_id": "7"}, "exercise_id must be"},
	})
}

func TestExportNoDeliveryPath(t *testing.T) {
	ff := newFakeFlow(t)
	d := newExportDeps(t, homeStripPolicy, "", "")
	text := callExportError(t, ff, d, sessionArgs())
	if text != "no delivery path configured: set EXPORT_BASE_URL (HTTP transport) or EXPORT_DIR" {
		t.Errorf("error = %q", text)
	}
	if reqs := ff.requests(); len(reqs) != 0 {
		t.Errorf("requests = %+v, want none", reqs)
	}
}

// The strip policy really does cover the fixture's first and last fixes.
func TestExportFixturePolicyCoversEnds(t *testing.T) {
	zone := loadTestPolicy(t, homeStripPolicy).Zones()[0].Polygon
	for _, ll := range []trackprivacy.LatLon{{Lat: 48.838001, Lon: 2.440151}, {Lat: 48.842225, Lon: 2.43466}} {
		if !zone.Contains(ll) {
			t.Fatalf("home strip does not contain %v", ll)
		}
	}
}

func TestExportHappyPath(t *testing.T) {
	d := newExportDeps(t, homeStripPolicy, "https://polar.example.com", "")
	p, _ := callExport(t, exportFixtureFlow(t), d, sessionArgs())
	if p.Type != "session_export" || p.SessionID != fixtureSessionID || p.ExerciseID != 9000000101 {
		t.Fatalf("header = %s/%d/%d", p.Type, p.SessionID, p.ExerciseID)
	}
	if p.File.Name != "session-9000000001.gpx" || p.File.MIMEType != "application/gpx+xml" || p.File.DownloadURL == nil {
		t.Fatalf("file = %+v", p.File)
	}
	e := storedEntry(t, d, *p.File.DownloadURL)
	sum := sha256.Sum256(e.Data)
	if p.File.SizeBytes != len(e.Data) || p.File.SHA256 != hex.EncodeToString(sum[:]) {
		t.Errorf("size/sha256 = %d/%s, want those of the stored bytes", p.File.SizeBytes, p.File.SHA256)
	}
	if _, err := time.Parse(time.RFC3339, p.File.ExpiresAt); err != nil || !strings.HasSuffix(p.File.ExpiresAt, "Z") {
		t.Errorf("expires_at = %q: %v", p.File.ExpiresAt, err)
	}
	if p.File.Path != nil {
		t.Errorf("path = %q, want none without EXPORT_DIR", *p.File.Path)
	}
	assertSanitizedGPX(t, d, e.Data, p.Report)
}

// assertSanitizedGPX checks a stored export against the strip policy: it
// parses, has no point in the zone and no heart rate, and matches the report.
func assertSanitizedGPX(t *testing.T, d ExportDeps, data []byte, r trackprivacy.Report) {
	t.Helper()
	if bytes.Contains(data, []byte("gpxtpx:hr")) {
		t.Error("GPX carries heart rate, which the policy strips")
	}
	act, err := trackprivacy.ReadGPX(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("stored GPX does not parse: %v", err)
	}
	zone := d.Policy.Zones()[0].Polygon
	for i, pt := range act.Points {
		if zone.Contains(pt.LatLon()) {
			t.Fatalf("point %d lies inside the zone", i)
		}
	}
	if r.PointsIn != 121 || len(act.Points) != r.PointsOut || r.PointsOut < 2 || r.PointsOut >= r.PointsIn {
		t.Errorf("report points = %d of %d, GPX has %d", r.PointsOut, r.PointsIn, len(act.Points))
	}
	if len(r.ZonesHit) != 1 || r.ZonesHit[0] != "home" {
		t.Errorf("zones_hit = %v, want [home]", r.ZonesHit)
	}
}

func TestExportTextBlock(t *testing.T) {
	d := newExportDeps(t, homeStripPolicy, "https://polar.example.com", "")
	p, text := callExport(t, exportFixtureFlow(t), d, sessionArgs())
	r := p.Report
	wantStart := "Exported session 9000000001 as session-9000000001.gpx (" + strconv.Itoa(p.File.SizeBytes) + " bytes): " +
		strconv.Itoa(r.PointsOut) + " of " + strconv.Itoa(r.PointsIn) + " points kept, "
	if !strings.HasPrefix(text, wantStart) {
		t.Errorf("text = %q, want it to start with %q", text, wantStart)
	}
	for _, want := range []string{
		"Zones removed: home.",
		"Download with: curl -fsSLo session-9000000001.gpx '" + *p.File.DownloadURL + "' — the link expires at " + p.File.ExpiresAt + ".",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("text = %q, want it to contain %q", text, want)
		}
	}
	if strings.Contains(text, "Also written to") {
		t.Errorf("text mentions a file without EXPORT_DIR: %q", text)
	}
}

func TestExportNoZoneCoordinatesInResult(t *testing.T) {
	d := newExportDeps(t, aroundPolicy, "https://polar.example.com", t.TempDir())
	res := callTool(t, ExportTrainingSessionGPXHandler(exportFixtureFlow(t).client(), d), sessionArgs())
	if res.IsError {
		t.Fatalf("export failed: %s", resultText(res))
	}
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	leaks := []string{aroundLat, aroundLon, "48.83817", "2.44011"}
	for _, z := range d.Policy.Zones() {
		for _, v := range z.Polygon {
			for _, f := range []float64{v.Lat, v.Lon} {
				leaks = append(leaks, strconv.FormatFloat(f, 'f', -1, 64), strconv.FormatFloat(f, 'f', 5, 64))
			}
		}
	}
	for _, s := range leaks {
		if bytes.Contains(b, []byte(s)) {
			t.Errorf("result contains zone coordinate %s", s)
		}
	}
	if !strings.Contains(string(b), `"zones_hit":["home"]`) {
		t.Errorf("the around zone was not hit, so this test proves little: %s", b)
	}
}

func TestExportToDir(t *testing.T) {
	dir := t.TempDir()
	d := newExportDeps(t, homeStripPolicy, "", dir)
	res := callTool(t, ExportTrainingSessionGPXHandler(exportFixtureFlow(t).client(), d), sessionArgs())
	if res.IsError {
		t.Fatalf("export failed: %s", resultText(res))
	}
	text := resultText(res)
	b, _ := json.Marshal(res.StructuredContent)
	if bytes.Contains(b, []byte("download_url")) {
		t.Errorf("payload has a download_url without EXPORT_BASE_URL: %s", b)
	}
	var p exportPayload
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(dir, "session-9000000001.gpx")
	if p.File.Path == nil || *p.File.Path != want {
		t.Fatalf("path = %v, want %s", p.File.Path, want)
	}
	fi, err := os.Stat(want)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("file mode = %v, want 0600", fi.Mode().Perm())
	}
	got, _ := os.ReadFile(want)
	sum := sha256.Sum256(got)
	if len(got) != p.File.SizeBytes || hex.EncodeToString(sum[:]) != p.File.SHA256 || d.Store.Len() != 1 {
		t.Errorf("file on disk (%d bytes) is not the stored export", len(got))
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 1 {
		t.Errorf("dir holds %d entries, want only the export", len(entries))
	}
	if strings.Contains(text, "curl") || !strings.HasSuffix(text, " Also written to "+want+".") {
		t.Errorf("text = %q, want no curl and the path", text)
	}
}

func TestExportExerciseID(t *testing.T) {
	d := newExportDeps(t, homeStripPolicy, "https://polar.example.com", "")
	p, _ := callExport(t, exportFixtureFlow(t), d, map[string]any{
		"session_id": float64(fixtureSessionID), "exercise_id": float64(9000000101),
	})
	if p.File.Name != "session-9000000001-9000000101.gpx" || p.ExerciseID != 9000000101 {
		t.Errorf("name = %q, exercise = %d", p.File.Name, p.ExerciseID)
	}
	if p.File.DownloadURL == nil || !strings.HasSuffix(*p.File.DownloadURL, "/session-9000000001-9000000101.gpx") {
		t.Errorf("download_url = %v", p.File.DownloadURL)
	}
}

func TestExportUnknownExercise(t *testing.T) {
	d := newExportDeps(t, homeStripPolicy, "https://polar.example.com", "")
	text := callExportError(t, exportFixtureFlow(t), d, map[string]any{
		"session_id": float64(fixtureSessionID), "exercise_id": float64(7),
	})
	if !strings.Contains(text, "not part of session") || d.Store.Len() != 0 {
		t.Errorf("error = %q, store holds %d", text, d.Store.Len())
	}
}

func TestExportUnknownSession(t *testing.T) {
	ff := newFakeFlow(t)
	ff.on("GET", "/api/training/analysis/404/details", 404, "text/plain", "")
	d := newExportDeps(t, homeStripPolicy, "https://polar.example.com", "")
	text := callExportError(t, ff, d, map[string]any{"session_id": float64(404)})
	if text != "No session with id 404." || d.Store.Len() != 0 {
		t.Errorf("error = %q, store holds %d", text, d.Store.Len())
	}
}

// assertNothingExported checks that a failed export left no trace.
func assertNothingExported(t *testing.T, d ExportDeps) {
	t.Helper()
	if n := d.Store.Len(); n != 0 {
		t.Errorf("store holds %d entries, want none", n)
	}
	if entries, _ := os.ReadDir(d.Dir); len(entries) != 0 {
		t.Errorf("EXPORT_DIR holds %d entries, want none", len(entries))
	}
}

func TestExportNoTrack(t *testing.T) {
	manual := `{"id":5,"exercises":{"6":{"id":6,"sport":{"id":1},"duration":"PT30M"}},
		"samples":{"6":{"HEART_RATE":null,"COORDINATE":null}},"zones":{"6":{}},"exerciseResultTargetData":{}}`
	ff := newFakeFlow(t)
	ff.on("GET", "/api/training/analysis/5/details", 200, "application/json", manual)
	d := newExportDeps(t, homeStripPolicy, "https://polar.example.com", t.TempDir())
	text := callExportError(t, ff, d, map[string]any{"session_id": float64(5)})
	want := "Session 5 has no GPS track for exercise 6 (manually entered sessions and indoor sports have none)."
	if text != want {
		t.Errorf("error = %q, want %q", text, want)
	}
	assertNothingExported(t, d)
}

func TestExportNoUTCOffset(t *testing.T) {
	noOffset := `{"id":5,"exercises":{"6":{"id":6,"sport":{"id":1},"startTime":"2026-06-02T09:00:00.000","duration":"PT2S"}},
		"periodData":null,
		"samples":{"6":{"COORDINATE":{"samples":[
			{"latitude":46.5,"longitude":6.6,"time":"PT0S"},{"latitude":46.5001,"longitude":6.6001,"time":"PT1S"}]}}}}`
	ff := newFakeFlow(t)
	ff.on("GET", "/api/training/analysis/5/details", 200, "application/json", noOffset)
	d := newExportDeps(t, homeStripPolicy, "https://polar.example.com", t.TempDir())
	text := callExportError(t, ff, d, map[string]any{"session_id": float64(5)})
	if text != "this session has no UTC offset, so its times cannot be exported" {
		t.Errorf("error = %q", text)
	}
	assertNothingExported(t, d)
}

func TestExportNothingLeft(t *testing.T) {
	d := newExportDeps(t, wholeTrackPolicy, "https://polar.example.com", t.TempDir())
	text := callExportError(t, exportFixtureFlow(t), d, sessionArgs())
	if text != "nothing left outside the privacy zones" {
		t.Errorf("error = %q", text)
	}
	assertNothingExported(t, d)
}

func TestExportRepeated(t *testing.T) {
	d := newExportDeps(t, homeStripPolicy, "https://polar.example.com", "")
	ff := exportFixtureFlow(t)
	p1, _ := callExport(t, ff, d, sessionArgs())
	p2, _ := callExport(t, ff, d, sessionArgs())
	if p1.File.DownloadURL == nil || p2.File.DownloadURL == nil || *p1.File.DownloadURL == *p2.File.DownloadURL {
		t.Fatalf("download_urls = %v, %v; want two different links", p1.File.DownloadURL, p2.File.DownloadURL)
	}
	e1, e2 := storedEntry(t, d, *p1.File.DownloadURL), storedEntry(t, d, *p2.File.DownloadURL)
	if !bytes.Equal(e1.Data, e2.Data) {
		t.Error("the two exports of one session differ")
	}
}
