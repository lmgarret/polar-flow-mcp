# Privacy-sanitised GPX export — Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Export one Polar session as a GPX file with privacy zones cut out, the loop closed on real points, and sensors stripped, delivered by a short-lived download URL.

**Architecture:** A standard-library-only package `internal/trackprivacy` (model, geometry, policy, sanitiser, GPX) that knows nothing about Polar or MCP. A mapper in `internal/convert` turns a Flow session into its `Activity`. An in-memory `internal/exportstore` holds finished files and serves them on a token-authorised route; a new MCP tool ties the three together.

**Tech Stack:** Go 1.26 (`CGO_ENABLED=0`), standard library, `github.com/mark3labs/mcp-go` v1.6.0 (already a dependency). No new dependencies.

**Spec:** `docs/superpowers/specs/2026-12-07-private-gpx-export-design.md` — read it before any task; this plan does not repeat its rationale.

## Global Constraints

- `internal/trackprivacy` imports the standard library only. Nothing from this module, nothing third-party.
- No fabricated point: every output point equals an input point, except for one uniform time shift.
- Fail closed: no code path may write or store an unsanitised file. Errors return before `exportstore.Put`.
- Zone coordinates never appear in tool results, tool errors or logs. The download id never appears in logs.
- `Sanitize` is deterministic: no clock, no `math/rand`, no map-iteration order in output.
- Canonical units and names from `CLAUDE.md`: seconds `*_s`, metres `*_m`, ISO 8601 UTC, real JSON nulls, empty lists as `[]` not `null`.
- Tool arguments are read only through the accessors in `internal/mcp/args.go`.
- Before every commit: `~/go/bin/golangci-lint run ./...` and `CGO_ENABLED=0 go test -count=1 ./...` both clean.
- Commit messages: conventional prefix (`feat:`, `test:`, `docs:`), no tool or assistant attribution.
- Work on branch `ccr-cbd1c6d8-hmwysy`.

## Review Focus

Inputs the spec implies but does not spell out; each has a test in the task named.

1. **Stationary or duplicate fixes** (identical consecutive positions or timestamps, e.g. waiting at a light): sanitising and loop search must not produce NaN, divide by zero, or drop the points. → Task 3.
2. **No zone touched** (a run elsewhere): the track is unchanged apart from stripped sensors, and the report has `zones_hit: []`, `loop_attempted: false`. → Task 3.
3. **Overlapping zones** (home zone overlapping a second zone): a point in either is removed; start and end count as "same zone" when they share at least one. → Task 3.
4. **Sensor series missing, shorter or longer than the GPS track** (strap dropped mid-run, GPS lost in a tunnel): the export succeeds; points without a reading have nil sensor values. → Task 5.
5. **Very long activity** (10 h at 1 Hz, 36 000 points): `Sanitize` finishes in well under a second because the loop search is bounded by `max_extra_trim_m`, not by track length. → Task 3.

---

## File Structure

| File | Responsibility |
|---|---|
| `internal/trackprivacy/model.go` | `Activity`, `Point`, `LatLon`, `Report` |
| `internal/trackprivacy/geo.go` | haversine, local projection, polygon containment and crossing |
| `internal/trackprivacy/policy.go` | policy JSON loading and validation |
| `internal/trackprivacy/zone.go` | derived-polygon construction |
| `internal/trackprivacy/sanitize.go` | the sanitisation pipeline |
| `internal/trackprivacy/gpx.go` | GPX 1.1 read and write |
| `internal/trackprivacy/isolation_test.go` | standard-library-only import check |
| `internal/convert/session_activity.go` | Flow session → `trackprivacy.Activity` |
| `internal/exportstore/store.go` | TTL store + download handler |
| `internal/config/config.go` | four new env vars |
| `cmd/polar-flow-mcp/main.go` | policy loading, store, route, log redaction, janitor |
| `internal/mcp/handlers_export.go` | tool handler + registration |

---

### Task 1: Model, geometry and the isolation guard

**Files:**
- Create: `internal/trackprivacy/model.go`, `geo.go`, `isolation_test.go`, `geo_test.go`

**Interfaces:**
- Produces:

```go
package trackprivacy

type LatLon struct{ Lat, Lon float64 }

type Point struct {
    Time       time.Time // UTC
    Lat, Lon   float64
    EleM       *float64
    HR         *int
    Cadence    *int
    PowerW     *int
    NewSegment bool
}

type Activity struct {
    Sport, Name string
    Points      []Point
}

type Polygon []LatLon

func HaversineM(a, b LatLon) float64
func (pg Polygon) Contains(p LatLon) bool       // boundary counts as inside
func (pg Polygon) CrossedBy(a, b LatLon) bool   // segment a–b intersects any edge
func (p Point) LatLon() LatLon
```

`Report` is defined in Task 3.

- [ ] **Step 1: Write `isolation_test.go`**

`TestStdlibOnly`: parse every non-test `.go` file in the package directory with `go/parser` (`parser.ImportsOnly`) and fail on any import path containing a dot in its first path element (`strings.Contains(strings.SplitN(path, "/", 2)[0], ".")`). This passes trivially now and guards every later task.

- [ ] **Step 2: Write failing `geo_test.go`**

```go
func TestHaversineM(t *testing.T) {
    // 0.001° of latitude ≈ 111.19 m
    got := HaversineM(LatLon{46.5, 6.6}, LatLon{46.501, 6.6})
    if math.Abs(got-111.19) > 0.5 { t.Fatalf("got %v", got) }
    if HaversineM(LatLon{46.5, 6.6}, LatLon{46.5, 6.6}) != 0 { t.Fatal("identical points") }
}

func TestPolygonContains(t *testing.T) {
    sq := Polygon{{46.50, 6.60}, {46.51, 6.60}, {46.51, 6.61}, {46.50, 6.61}}
    for _, tc := range []struct{ p LatLon; want bool }{
        {LatLon{46.505, 6.605}, true},
        {LatLon{46.52, 6.605}, false},
        {LatLon{46.50, 6.605}, true}, // on an edge
        {LatLon{46.50, 6.60}, true},  // on a vertex
    } { /* assert sq.Contains(tc.p) == tc.want */ }
}

func TestPolygonCrossedBy(t *testing.T) {
    sq := Polygon{{46.50, 6.60}, {46.51, 6.60}, {46.51, 6.61}, {46.50, 6.61}}
    // both ends outside, line passes through
    if !sq.CrossedBy(LatLon{46.505, 6.59}, LatLon{46.505, 6.62}) { t.Fatal("through") }
    // both ends outside, line misses
    if sq.CrossedBy(LatLon{46.52, 6.59}, LatLon{46.52, 6.62}) { t.Fatal("miss") }
    // zero-length segment outside
    if sq.CrossedBy(LatLon{46.52, 6.59}, LatLon{46.52, 6.59}) { t.Fatal("degenerate") }
}
```

- [ ] **Step 3: Run** `CGO_ENABLED=0 go test -count=1 ./internal/trackprivacy/` — expect compile failure.

- [ ] **Step 4: Implement `model.go` and `geo.go`**

Earth radius 6 371 000 m. Containment and crossing work on raw lat/lon treated as planar (zones are at most a few km wide); use ray casting with an explicit on-edge check, and standard segment–segment orientation tests.

- [ ] **Step 5: Run the tests** — expect PASS. Run lint.

- [ ] **Step 6: Commit** `feat: add trackprivacy model and geometry`

---

### Task 2: Policy loading and derived zone polygons

**Files:**
- Create: `internal/trackprivacy/policy.go`, `zone.go`, `policy_test.go`, `zone_test.go`

**Interfaces:**
- Consumes: `LatLon`, `Polygon`, `HaversineM` (Task 1).
- Produces:

```go
type Zone struct {
    Name    string
    Polygon Polygon // resolved: explicit, or derived from around+radius
}

type Policy struct{ /* unexported fields */ }

func LoadPolicy(r io.Reader) (*Policy, error)
func (p *Policy) Zones() []Zone // resolved, in file order
```

Unexported fields later tasks read (same package): `keep map[string]bool`, `closeLoop bool`, `joinToleranceM float64`, `maxExtraTrimM float64`, `startRoundingMin int`.

- [ ] **Step 1: Write failing `policy_test.go`**

`TestLoadPolicyValid`: the spec's example file loads; `Zones()` has 2 entries named `home`, `work`; `work`'s polygon equals the 4 given vertices; defaults applied when keys are omitted: `keep = {elevation}`, `closeLoop = true`, `joinToleranceM = 15`, `maxExtraTrimM = 1000`, `startRoundingMin = 0`.

`TestLoadPolicyErrors` — table; each case's error must contain the quoted substring:

| Input | Substring |
|---|---|
| `{}` | `zones` |
| `{"zones": []}` | `allow_no_zones` |
| `{"zones": [], "allow_no_zones": true}` | *(valid, no error)* |
| unknown top-level key `"foo": 1` | `foo` |
| zone with both `around` and `polygon` | `zones[0]` |
| zone with neither | `zones[0]` |
| `around` zone, no `salt` | `salt` |
| `around` zone, `radius_m` 0 or 20001 | `radius_m` |
| `around.lat` 91 | `lat` |
| polygon with 2 vertices | `polygon` |
| polygon vertex `[46.5]` (not a pair) | `polygon` |
| two zones named `home` | `home` |
| zone name empty | `name` |
| `keep: ["heartrate"]` | `heartrate` |
| `join_tolerance_m` 4 or 51 | `join_tolerance_m` |
| `max_extra_trim_m` -1 or 5001 | `max_extra_trim_m` |
| `start_rounding_min` -1 or 1441 | `start_rounding_min` |
| trailing data after the JSON object | `trailing` |

`radius_m` range is 50–20000 (not in the spec; fixed here).

- [ ] **Step 2: Write failing `zone_test.go`**

`TestDerivedPolygonInvariants`: for 200 salts (`fmt.Sprintf("salt-%d", i)`) × radii {50, 500, 5000} at point (46.5191, 6.6323), zone name `"home"`, assert on the resolved polygon:
- 8 ≤ vertex count ≤ 12;
- `Contains(point)`;
- distance from the point to every edge ≥ `0.3 × radius` (compute in the local metre frame);
- distance from the point to the polygon centroid ≥ `0.25 × radius`;
- no two non-adjacent edges intersect.

`TestDerivedPolygonDeterministic`: same inputs twice → `reflect.DeepEqual`; changing the salt, the name, the point or the radius each changes the polygon.

- [ ] **Step 3: Run** — expect FAIL.

- [ ] **Step 4: Implement `policy.go`**

Decode with `json.Decoder` + `DisallowUnknownFields`, then check `dec.More()`/a second `Decode` returning `io.EOF` for trailing data. Use pointer fields to tell "absent" from zero. Polygon vertices are `[lat, lon]` pairs.

- [ ] **Step 5: Implement `zone.go`** — `func derivePolygon(salt, name string, around LatLon, radiusM float64) Polygon`

Randomness: a byte stream from `HMAC-SHA256(key=salt, msg=name|lat|lon|radius|counter)` with lat/lon/radius formatted by `strconv.FormatFloat(v, 'f', -1, 64)`; draw uniform floats in [0,1) from successive 8-byte chunks. Work in a local metre frame centred on `around` (x = Δlon·cos(lat)·111 320, y = Δlat·110 540), then convert back.

Construction that satisfies the invariants (the tests are the contract; this is known to pass them):
1. Centre `C` = `around` + `d`·(cos θ, sin θ), with θ ∈ [0, 2π) and `d` ∈ [0.25, 0.30]·R.
2. `n` ∈ {8,…,12}.
3. Vertex `i` at angle `2π·i/n + j_i`, `j_i` ∈ ±0.25·(2π/n), radius `r_i` ∈ [0.80, 1.25]·R, measured from `C`.

- [ ] **Step 6: Run the tests** — expect PASS. Lint.

- [ ] **Step 7: Commit** `feat: add trackprivacy policy loading and derived zones`

---

### Task 3: The sanitiser

**Files:**
- Create: `internal/trackprivacy/sanitize.go`, `sanitize_test.go`
- Modify: `internal/trackprivacy/model.go` (add `Report`)

**Interfaces:**
- Consumes: Tasks 1–2.
- Produces:

```go
var ErrNothingLeft = errors.New("nothing left outside the privacy zones")

type Report struct {
    PointsIn      int      `json:"points_in"`
    PointsOut     int      `json:"points_out"`
    DistanceInM   float64  `json:"distance_in_m"`
    DistanceOutM  float64  `json:"distance_out_m"`
    DurationInS   int      `json:"duration_in_s"`
    DurationOutS  int      `json:"duration_out_s"`
    ZonesHit      []string `json:"zones_hit"`       // file order, never nil
    HeadTrimmedM  float64  `json:"head_trimmed_m"`  // path from original first point to output first point
    TailTrimmedM  float64  `json:"tail_trimmed_m"`
    InteriorCuts  int      `json:"interior_cuts"`
    LoopAttempted bool     `json:"loop_attempted"`
    LoopClosed    bool     `json:"loop_closed"`
    Stripped      []string `json:"stripped"`        // subset of hr,cadence,power,elevation in that order, never nil
    StartShiftS   int      `json:"start_shift_s"`   // ≤ 0
}

func (p *Policy) Sanitize(a Activity) (Activity, Report, error)
```

Distances are rounded to 0.1 m in the report. `DistanceOutM` does not count the gap across a segment boundary; `DistanceInM` counts every consecutive pair.

- [ ] **Step 1: Write test helpers in `sanitize_test.go`**

`policyFor(t, json string) *Policy` and a track builder `walk(start time.Time, pts ...LatLon) Activity` placing points 1 s apart with HR 140, cadence 85, power 200, elevation 400 on each. Use an explicit square zone `home` = `{46.5000,6.6000},{46.5020,6.6000},{46.5020,6.6030},{46.5000,6.6030}` so expected cut indices are obvious. Build tracks from a helper that interpolates between waypoints every ~3 m.

- [ ] **Step 2: Write the failing behaviour tests**

Each asserts on output points and the report:

| Test | Track | Expect |
|---|---|---|
| `TestHeadAndTailRemoved` | starts and ends inside `home`, leaves east and returns by the same street | no output point inside zone; `ZonesHit == ["home"]`; `HeadTrimmedM > 0`, `TailTrimmedM > 0` |
| `TestLoopClosesOnSharedStreet` | same; legs overlap for 300 m outside the zone | `LoopAttempted && LoopClosed`; `HaversineM(first, last) ≤ 15` |
| `TestLoopStaysOpenOnDisjointLegs` | leaves east, returns from the north, legs never within 15 m outside the zone | `LoopAttempted && !LoopClosed`; first/last are the plain-trim points |
| `TestLoopMinimisesExtraTrim` | legs overlap from the zone edge out to 300 m | output starts within 20 m of path length from the plain-trim cut (does not jump to the far end of the overlap) |
| `TestMaxExtraTrimRespected` | legs only meet 400 m out; policy `max_extra_trim_m: 200` | `!LoopClosed` |
| `TestOneWayNotClosed` | starts inside, ends 2 km away | `!LoopAttempted`; `TailTrimmedM == 0` |
| `TestDifferentZonesNotClosed` | starts in `home`, ends in a second zone `work` | `!LoopAttempted`; both in `ZonesHit` |
| `TestInteriorPassIsCut` | starts outside, passes through `home` mid-way, ends outside | `InteriorCuts == 1`; exactly one output point after the first has `NewSegment`; `DistanceOutM` excludes the gap |
| `TestLineCrossingSplits` | two consecutive points both outside whose line crosses `home` (10 s gap) | no point removed (`PointsOut == PointsIn`); second point `NewSegment`; `InteriorCuts == 1` |
| `TestSensorsStrippedByDefault` | any | output `HR`, `Cadence`, `PowerW` all nil, `EleM` kept; `Stripped == ["hr","cadence","power"]` |
| `TestKeepList` | policy `keep: ["hr"]` | `HR` kept, `EleM` nil; `Stripped == ["cadence","power","elevation"]` |
| `TestStartRounding` | first kept point at 07:13:42Z, `start_rounding_min: 15` | output starts 07:00:00Z; `StartShiftS == -822`; every inter-point gap unchanged |
| `TestNothingLeft` | whole track inside zone | `errors.Is(err, ErrNothingLeft)` |
| `TestSinglePointLeft` | one point outside | `ErrNothingLeft` |
| `TestInvalidInput` | timestamps out of order; lat 95 | error mentioning `time` / `lat`; not `ErrNothingLeft` |
| `TestDeterministic` | any | two runs → `reflect.DeepEqual` activities and reports |
| `TestNoPointFabricated` | every track above | each output point, shifted back by `StartShiftS`, equals some input point in time, lat, lon |

- [ ] **Step 3: Write the Review Focus tests**

- `TestStationaryAndDuplicateFixes`: a track with 30 identical consecutive positions outside the zone and two points sharing a timestamp, inside the loop-search window → no error, no NaN in the report (`math.IsNaN` on every float field), the 30 points all present.
- `TestNoZoneTouched`: track 5 km from any zone → positions and times identical to input; `ZonesHit` is non-nil and empty; `!LoopAttempted`; `HeadTrimmedM == 0`.
- `TestOverlappingZones`: two overlapping squares; start in both, end only in the second → `LoopAttempted` is true; points in either are removed.
- `TestLongActivityIsFast`: 36 000 points looping back to the start zone → `Sanitize` returns within 500 ms (`time.Since`), skipped under `testing.Short()`.

- [ ] **Step 4: Run** — expect FAIL.

- [ ] **Step 5: Implement `Sanitize`** following the spec's "Sanitisation steps, in order". Decisions the spec leaves open:

- "Same zone" = the first and last input points share at least one containing zone.
- `H` = output points of the **first** segment from its start while cumulative path ≤ `maxExtraTrimM`; `T` = points of the **last** segment, walking backwards, likewise. A candidate pair needs `index(h) < index(t)` and at least 2 points between them inclusive.
- Cost of a pair = path(first kept → h) + path(t → last kept). Lowest cost wins; ties → smaller `HaversineM(h, t)`; then lowest `h` index.
- The first output point never has `NewSegment` set.
- Sensor stripping and the time shift are applied to a copy; the input slice is not mutated (assert this in `TestDeterministic` by comparing the input before and after).

- [ ] **Step 6: Run the tests** — expect PASS. Lint.

- [ ] **Step 7: Commit** `feat: add trackprivacy sanitiser`

---

### Task 4: GPX read and write

**Files:**
- Create: `internal/trackprivacy/gpx.go`, `gpx_test.go`, `testdata/golden.gpx`, `testdata/thirdparty.gpx`

**Interfaces:**
- Consumes: `Activity`, `Point` (Task 1).
- Produces: `func WriteGPX(w io.Writer, a Activity) error`, `func ReadGPX(r io.Reader) (Activity, error)`.

Fixed values: root `<gpx version="1.1" creator="trackprivacy" xmlns="http://www.topografix.com/GPX/1/1" xmlns:gpxtpx="http://www.garmin.com/xmlschemas/TrackPointExtension/v1">`; time layout `2006-01-02T15:04:05Z` (sub-second precision dropped on write); lat/lon with 7 decimals; `<ele>` with 1 decimal; HR `gpxtpx:hr`, cadence `gpxtpx:cad` inside `<extensions><gpxtpx:TrackPointExtension>`; power as `<extensions><power>`. `<name>` and `<type>` under `<trk>` only when non-empty. No `<metadata>` element.

- [ ] **Step 1: Write failing tests**

- `TestWriteGPXGolden`: a 4-point, 2-segment activity (second segment via `NewSegment`), `Sport: "running"`, first point with HR 150 / cadence 88 / power 210 / ele 412.34, others bare → output equals `testdata/golden.gpx` byte for byte (write the golden file by hand from the fixed values above; 2 `<trkseg>` elements).
- `TestWriteGPXOmitsAbsent`: activity with all sensors nil and empty name/sport → output contains none of `extensions`, `<ele>`, `<name>`, `<type>`, `metadata`.
- `TestWriteGPXEscapes`: `Name: "a<b&c"` → output parses with `encoding/xml` and `ReadGPX` returns the same name.
- `TestRoundTrip`: `ReadGPX(WriteGPX(a))` equals `a` (times truncated to seconds, floats within 1e-7 / 0.05).
- `TestReadThirdParty`: `testdata/thirdparty.gpx` — hand-written, 2 `<trk>` each with 1 `<trkseg>`, a `<metadata>` block, `gpxtpx:hr` and an `ns3:`-prefixed TrackPointExtension, times with fractional seconds and a `+02:00` offset → 2 segments, times converted to UTC, HR read under either prefix.
- `TestReadErrors`: a trackpoint without `<time>` → error containing `time`; non-GPX XML → error; empty input → error.

- [ ] **Step 2: Run** — expect FAIL.

- [ ] **Step 3: Implement.** Write with a `bufio.Writer` and `fmt.Fprintf` plus `xml.EscapeText` (namespaced output is awkward with `encoding/xml` marshalling). Read with `xml.Decoder` token walking, matching on local element names so any namespace prefix works. Each `<trkseg>` after the first, across all `<trk>`, sets `NewSegment` on its first point.

- [ ] **Step 4: Run the tests** — expect PASS. Confirm `TestStdlibOnly` still passes. Lint.

- [ ] **Step 5: Commit** `feat: add trackprivacy GPX reader and writer`

---

### Task 5: Flow session → Activity mapper

**Files:**
- Create: `internal/convert/session_activity.go`, `session_activity_test.go`
- Read first: `internal/convert/dto_session_track.go`, `dto_session_samples.go`, `dto_session_details.go` (`parseLocal`), `internal/flow/openapi.yaml` (session details schema), `internal/flow/gen/oas_schemas_gen.go` (`SessionDetails`, `SampleBlock`, `PeriodTime`)

**Interfaces:**
- Consumes: `trackprivacy.Activity`, `trackprivacy.Point`.
- Produces:

```go
var ErrNoTrack = errors.New("the exercise has no GPS track")
var ErrNoUTCOffset = errors.New("the session carries no UTC offset")

// SessionActivity maps one exercise at full resolution (no down-sampling).
func SessionActivity(d *gen.SessionDetails, exerciseID int64) (trackprivacy.Activity, error)
```

- [ ] **Step 1: Investigate and record (no code)**

Answer both from the vendored spec, the generated types and the existing test fixtures (`internal/convert/*_test.go`, `internal/mcp/fakeflow_test.go`):

1. Where does the details response carry the UTC offset for an exercise's start (`timezoneOffsetInMilliseconds` on a `PeriodTime`, or elsewhere)?
2. How are HR / cadence / power series timed relative to `COORDINATE` fixes: a fixed recording interval from the exercise start, or per-sample offsets?

Write the answers as a comment block at the top of `session_activity.go`. **If no UTC offset is reachable from `gen.SessionDetails`, stop and report to the coordinator; do not guess an offset and do not default to UTC.**

- [ ] **Step 2: Write failing tests** using the same fixture-building style as `dto_session_track_test.go`

- `TestSessionActivityBasic`: exercise starting `2026-06-02T09:00:00` local with offset +7 200 000 ms, 3 fixes at 0 s, 1 s, 2 s → `Points[0].Time == 2026-06-02T07:00:00Z`, `Points[2].Time` 2 s later; lat/lon/altitude copied; `len(Points) == 3` even though the fixture would be down-sampled by `FromWireSessionTrack` with a small `maxPoints`.
- `TestSessionActivitySensorsJoinedByTime`: HR series 120, 121, 122 at the fixes' times → each point carries its HR; cadence and power likewise.
- `TestSessionActivitySport`: `Sport` equals `SportCategory(name, id)` for the exercise's sport.
- `TestSessionActivityInvalidFixSkipped`: a fix with lat 0/NaN-style invalid position (same rule as `validLatLon`) is dropped.
- `TestSessionActivityNoTrack`: exercise without `COORDINATE` → `errors.Is(err, ErrNoTrack)`.
- `TestSessionActivityNoOffset`: offset absent → `errors.Is(err, ErrNoUTCOffset)`.
- Review Focus — `TestSessionActivityRaggedSensors`: HR series shorter than the track (stops halfway), power series absent, cadence series longer than the track → no error; points past the end of HR have `HR == nil`; all `PowerW == nil`; extra cadence samples ignored.

- [ ] **Step 3: Run** — expect FAIL.

- [ ] **Step 4: Implement.** Keep fix offsets as float seconds (`ISO8601DurationToSecondsF`), not the rounded `fixOffsetS`. Join sensors to a fix by nearest sample time within half the series' recording interval; otherwise nil. Reuse `validLatLon` and `parseLocal`.

- [ ] **Step 5: Run the tests** — expect PASS. Lint.

- [ ] **Step 6: Commit** `feat: map a Flow session to a trackprivacy activity`

---

### Task 6: Export store and download handler

**Files:**
- Create: `internal/exportstore/store.go`, `store_test.go`

**Interfaces:**
- Produces:

```go
package exportstore

const (
    MaxEntries = 20
    MaxBytes   = 32 << 20
)

type Entry struct {
    ID      string    // 32 random bytes, base64.RawURLEncoding (43 chars)
    Name    string
    MIME    string
    SHA256  string    // lowercase hex
    Data    []byte
    Created time.Time
    Expires time.Time
}

func New(ttl time.Duration, now func() time.Time) *Store
func (s *Store) Put(name, mime string, data []byte) (Entry, error)
func (s *Store) Get(id string) (Entry, bool)
func (s *Store) Sweep()                 // drop expired entries
func (s *Store) Len() int               // live entries, after sweeping
func (s *Store) Handler() http.Handler  // expects r.PathValue("id") and r.PathValue("filename")
```

- [ ] **Step 1: Write failing tests** with an injected clock (`now` closure over a variable)

- `TestPutGet`: `Put` returns a 43-char ID, `SHA256` matching `sha256.Sum256(data)`, `Expires == Created + ttl`; `Get` returns it; two `Put`s of the same bytes get different IDs.
- `TestExpiry`: advance the clock past `ttl` → `Get` false; one nanosecond before → true.
- `TestMultiRead`: `Get` three times → all succeed.
- `TestEvictsOldestByCount`: 21 `Put`s → first ID gone, other 20 present.
- `TestEvictsOldestByBytes`: three 12 MiB entries → first gone, total ≤ `MaxBytes`.
- `TestPutTooLarge`: `MaxBytes+1` bytes → error, store unchanged.
- `TestConcurrentPutGet`: 50 goroutines each `Put` then `Get` their own ID → no panic, each either finds its entry or was evicted (never another entry's data).
- Handler tests (mount with `mux.Handle("GET /exports/{id}/{filename}", s.Handler())`, use `httptest`):
  - `TestHandlerServes`: 200; body equals data; `Content-Type: application/gpx+xml`; `Content-Disposition: attachment; filename="session-1.gpx"`; `Cache-Control: no-store`; `X-Content-Type-Options: nosniff`.
  - `TestHandlerHead`: `HEAD` → 200, empty body, `Content-Length` set.
  - `TestHandlerRange`: `Range: bytes=0-9` → 206 with 10 bytes.
  - `TestHandlerNotFoundIsUniform`: unknown id, expired id, and right id with wrong filename → all 404 with byte-identical bodies and headers (compare the three recorded responses).

- [ ] **Step 2: Run** — expect FAIL.

- [ ] **Step 3: Implement.** `sync.Mutex`; entries kept in insertion order; `Put` and `Get` sweep expired entries first; `Put` copies `data`. Handler uses `http.ServeContent` with `bytes.NewReader` and `Created` as modtime; compare the filename with `subtle.ConstantTimeCompare`; 404 via one shared helper that writes a fixed body.

- [ ] **Step 4: Run the tests** — expect PASS. Lint.

- [ ] **Step 5: Commit** `feat: add in-memory export store with download handler`

---

### Task 7: Configuration, startup wiring, route and log redaction

**Files:**
- Modify: `internal/config/config.go`, `internal/config/config_test.go`
- Modify: `cmd/polar-flow-mcp/main.go`, `cmd/polar-flow-mcp/main_test.go`

**Interfaces:**
- Consumes: `trackprivacy.LoadPolicy` (Task 2), `exportstore.New`, `Store.Handler`, `Store.Sweep` (Task 6).
- Produces, on `config.Config`:

```go
PrivacyPolicyPath string        // PRIVACY_POLICY_PATH; "" = export disabled
ExportBaseURL     string        // EXPORT_BASE_URL, else OAuth.PublicURL; no trailing slash
ExportDir         string        // EXPORT_DIR
ExportTTL         time.Duration // EXPORT_TTL, default 10m, 1m–60m
```

and in `main.go`:

```go
// loadPrivacyPolicy opens and validates the policy file; warns when the file
// is readable by group or other.
func loadPrivacyPolicy(path string, log *slog.Logger) (*trackprivacy.Policy, error)

// redactPath returns "/exports/…" for any path under /exports/, else the path.
func redactPath(p string) string
```

- [ ] **Step 1: Write failing config tests** (follow the existing table style in `config_test.go`)

- defaults: all four unset → `""`, `""`, `""`, `10m`.
- `EXPORT_BASE_URL=https://polar.example.com/` → stored without the trailing slash.
- `EXPORT_BASE_URL` unset, `OAUTH_PUBLIC_URL=https://p.example.com` → `ExportBaseURL == "https://p.example.com"`.
- `EXPORT_BASE_URL` set explicitly wins over `OAUTH_PUBLIC_URL`.
- errors naming the variable: `EXPORT_BASE_URL=ftp://x`, `=polar.example.com` (no scheme), `=https://x/path`, `=https://x?q=1`; `EXPORT_TTL=30s`, `=61m`, `=abc`; `EXPORT_DIR` pointing at a regular file.
- `EXPORT_TTL=5m` → 5 minutes. Use the same duration parser the OAuth TTLs use.
- `EXPORT_DIR` set to a missing directory → created with mode `0700`.

- [ ] **Step 2: Write failing `main_test.go` tests**

- `TestLoadPrivacyPolicy`: valid file in `t.TempDir()` (mode 0600) → policy, no warning; same file `chmod 0644` → policy plus one warning record (capture with a `slog` handler over a buffer); invalid JSON → error containing the path; missing file → error.
- `TestRedactPath`: `/exports/abc/session-1.gpx` → `/exports/…`; `/exports/` → `/exports/…`; `/mcp` → `/mcp`; `/exportsx` → `/exportsx`.
- `TestHTTPLoggingRedactsExportPath`: send `GET /exports/SECRETID/f.gpx` through `withHTTPLogging` with a buffer-backed logger → the log output does not contain `SECRETID`.

- [ ] **Step 3: Run** — expect FAIL.

- [ ] **Step 4: Implement config parsing**, then wire `main.go`:

- When `cfg.PrivacyPolicyPath != ""`: load the policy (fatal on error), create `exportstore.New(cfg.ExportTTL, time.Now)`, and start a goroutine ticking every minute until `ctx` is done that calls `store.Sweep()` and, when `cfg.ExportDir != ""`, removes files matching `session-*.gpx` in it whose mtime is older than `cfg.ExportTTL`.
- HTTP transport only: `mux.Handle("GET /exports/{id}/{filename}", store.Handler())` — registered on the bare mux, not wrapped by `mcpHandler`'s auth.
- In `withHTTPLogging`, log `redactPath(r.URL.Path)` wherever the path is logged.
- Leave a `// TODO(task 8)` at the point where the export tool will be registered, passing policy, store, `cfg.ExportBaseURL` (empty on stdio) and `cfg.ExportDir`.

- [ ] **Step 5: Run the tests** — expect PASS. Lint.

- [ ] **Step 6: Commit** `feat: add export configuration, download route and log redaction`

---

### Task 8: The `export_training_session_gpx` tool

**Files:**
- Create: `internal/mcp/handlers_export.go`, `handlers_export_test.go`
- Modify: `cmd/polar-flow-mcp/main.go` (replace the Task 7 TODO)
- Read first: `internal/mcp/handlers_track.go` (same argument and lookup pattern), `internal/mcp/fakeflow_test.go`, `internal/mcp/handlers_track_test.go`

**Interfaces:**
- Consumes: `convert.SessionActivity`, `convert.ErrNoTrack`, `convert.ErrNoUTCOffset` (Task 5); `(*trackprivacy.Policy).Sanitize`, `trackprivacy.WriteGPX`, `trackprivacy.ErrNothingLeft`, `trackprivacy.Report` (Tasks 3–4); `exportstore.Store.Put`, `exportstore.Entry` (Task 6); `idArg`, `intArgRange`, `pickExercise`, `withLogging` (existing).
- Produces:

```go
type ExportDeps struct {
    Policy  *trackprivacy.Policy
    Store   *exportstore.Store
    BaseURL string // "" on stdio or when unset
    Dir     string // "" when unset
}

func RegisterExportTool(s *server.MCPServer, fc *flow.Client, d ExportDeps)
func ExportTrainingSessionGPXHandler(fc *flow.Client, d ExportDeps) func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error)
```

Result payload (JSON, also returned as structured content the way the other handlers do):

```go
type sessionExport struct {
    Type       string             `json:"type"` // "session_export"
    SessionID  int64              `json:"session_id"`
    ExerciseID int64              `json:"exercise_id"`
    File       exportFile         `json:"file"`
    Report     trackprivacy.Report `json:"report"`
}
type exportFile struct {
    Name        string `json:"name"`
    MIMEType    string `json:"mime_type"`   // "application/gpx+xml"
    SizeBytes   int    `json:"size_bytes"`
    SHA256      string `json:"sha256"`
    ExpiresAt   string `json:"expires_at"`  // RFC 3339 UTC
    DownloadURL string `json:"download_url,omitempty"`
    Path        string `json:"path,omitempty"`
}
```

File name: `session-<session_id>.gpx` when `exercise_id` was not given, else `session-<session_id>-<exercise_id>.gpx`. `DownloadURL = BaseURL + "/exports/" + ID + "/" + name`. With `Dir` set, the file is also written to `filepath.Join(Dir, name)` with mode `0600` and that path returned.

Text block (exact wording; omit the sentence whose field is absent):

> `Exported session <id> as <name> (<size> bytes): <points_out> of <points_in> points kept, <distance_out_m> m of <distance_in_m> m. Zones removed: <names or "none">. Loop closed: <yes|no|not applicable>. Download with: curl -fsSLo <name> '<download_url>' — the link expires at <expires_at>. Also written to <path>.`

Error texts (tool errors, `IsError`): no delivery path → `no delivery path configured: set EXPORT_BASE_URL (HTTP transport) or EXPORT_DIR`; `ErrNoTrack` → the same notice wording `get_training_session_track` uses, as an error; `ErrNothingLeft` → `nothing left outside the privacy zones`; `ErrNoUTCOffset` → `this session has no UTC offset, so its times cannot be exported`.

- [ ] **Step 1: Write failing validation and precondition tests**

- `runValidationCases` table: missing `session_id`; `session_id` as a string, 0, negative, 1.5; `exercise_id` 0, as a string. Each error names the argument; nothing reaches the fake.
- `TestExportNoDeliveryPath`: `BaseURL == ""`, `Dir == ""` → the error above, and `ff.requests()` is empty.

- [ ] **Step 2: Write failing behaviour tests** against the Flow fake, with a policy whose explicit polygon covers the fixture track's start and end

- `TestExportHappyPath`: `BaseURL = "https://polar.example.com"` → not an error; payload `type == "session_export"`; `download_url` has the form `https://polar.example.com/exports/<43 chars>/session-<id>.gpx`; fetching that id from the store returns bytes that `trackprivacy.ReadGPX` parses, with no point inside the zone and no `gpxtpx:hr` in the text; `size_bytes` and `sha256` match the stored bytes; `expires_at` parses as RFC 3339.
- `TestExportTextBlock`: the text contains `curl -fsSLo session-<id>.gpx '` followed by the download URL, and `Zones removed: home`.
- `TestExportNoZoneCoordinatesInResult`: marshal the whole `CallToolResult` (text and structured) → it contains none of the policy's coordinate strings (use distinctive literals such as `46.519173`) — the zone is given as `around` + `radius_m` here.
- `TestExportToDir`: `Dir = t.TempDir()`, `BaseURL == ""` → `path` set, file exists with mode `0600` and equals the stored bytes; no `download_url` key in the JSON; the text has no `curl`.
- `TestExportExerciseID`: explicit `exercise_id` → name `session-<sid>-<eid>.gpx`.
- `TestExportUnknownSession`: fake answers not-found → same text `get_training_session_track` gives for an unknown session; `d.Store.Len() == 0`.
- `TestExportNoTrack`, `TestExportNothingLeft` (policy zone covering the whole track): the error texts above; `d.Store.Len() == 0` in both, and `Dir` (when set) stays empty.
- `TestExportRepeated`: two calls → two different `download_url`s, both retrievable.

- [ ] **Step 3: Run** — expect FAIL.

- [ ] **Step 4: Implement the handler.** Order: validate args → check delivery path → `fc.GetTrainingSessionDetails` → `pickExercise` → `convert.SessionActivity` → `Sanitize` → `WriteGPX` into a buffer → `Store.Put` → optional file write → result. Nothing is stored or written before `Sanitize` and `WriteGPX` both succeed.

- [ ] **Step 5: Register the tool** in `RegisterExportTool` and call it from `main.go` only when a policy was loaded. Tool definition:

- Name `export_training_session_gpx`; `session_id` (`WithInteger`, required, `Min(1)`), `exercise_id` (`WithInteger`, `Min(1)`), described like `get_training_session_track`'s.
- Mark it read-only via the same annotation the other read tools in `mcp.go` use, if they use one.
- Description must state: what is removed (points inside the server's privacy zones, including passes through them mid-activity; sensors per the server policy); that a loop starting and ending in the same zone is closed on recorded points only, otherwise trimmed; that the policy is server-side and cannot be changed from the call; every `report` field with its unit; that `download_url` is fetched with a plain HTTP GET, needs no credentials, can be fetched more than once, and expires at `expires_at`; that the file itself is never returned inline. End with a worked example: `{"session_id": 9000000001}`.

- [ ] **Step 6: Add a registration test** in `cmd/polar-flow-mcp/main_test.go` or `internal/mcp`: with no policy the server's tool list has no `export_training_session_gpx`; with one, it does.

- [ ] **Step 7: Run the full suite** — `CGO_ENABLED=0 go test -count=1 ./...` — expect PASS. Lint.

- [ ] **Step 8: Commit** `feat: add export_training_session_gpx tool`

---

### Task 9: Documentation, skill and final verification

**Files:**
- Modify: `README.md`, `CLAUDE.md`, `internal/flow/README.md` (only if it lists tools or env vars)
- Create: `docs/src/content/docs/reference/export-gpx.md`, `docs/src/content/docs/guides/private-gpx-export.md`, `docs/src/content/docs/explanation/track-privacy.md`
- Modify: the env-var and tool reference pages under `docs/src/content/docs/reference/` that list existing variables and tools; the sidebar in `docs/astro.config.mjs` if pages are listed there explicitly
- Modify: `skill/polar-flow/` (one workflow), `skill/evals/polar-flow.json` (one eval)

- [ ] **Step 1: `CLAUDE.md`**

- Tools table: add `export_training_session_gpx` — one line in the table's existing style.
- Layout line: add `trackprivacy` and `exportstore` to `internal/{…}` with a clause each.
- Critical Decisions, two new rows: (a) **`internal/trackprivacy` is standard-library-only and imports nothing from this module** — it is to be extracted as its own module and CLI; enforced by `TestStdlibOnly`. (b) **Token-authorised `/exports/{id}/{filename}` outside inbound auth; export tool registered only with `PRIVACY_POLICY_PATH`** — an agent's shell must fetch without credentials; the 256-bit id is the authorisation, the path is redacted in logs, and there is no unsanitised export path. Note in (b) that an MCP resource for exports was deferred because it conflicts with the public cache hints row.

- [ ] **Step 2: `README.md`** — tool in the tool list; the four env vars in the configuration table with defaults and ranges from the spec.

- [ ] **Step 3: Docs site**

- Reference `export-gpx.md`: arguments, full result shape, every report field with its unit, error messages, the policy file format with every key, default and range (including `radius_m` 50–20000 and `allow_no_zones`).
- Guide `private-gpx-export.md`: write a policy file; set the env vars; fetch from Claude Code and from Open WebUI with Open Terminal (`curl -fsSLo …`), including the note that `EXPORT_BASE_URL` may be an internal Docker address and that a reverse proxy must pass `/exports/` without a sign-in page.
- Explanation `track-privacy.md`: how zones are derived, how the loop is closed, and the "accepted limits" list from the spec's Documentation section, verbatim in substance.
- Cross-page links are root-absolute with the base: `/polar-flow-mcp/<group>/<page>/`.

- [ ] **Step 4: Skill** — in `skill/polar-flow/`, add the cross-tool workflow only: "to share a session elsewhere, call `export_training_session_gpx`, fetch `download_url` from a shell, never paste file contents into chat; if there is no shell, give the user the link". No parameters or limits. Add one eval to `skill/evals/polar-flow.json` in the existing format checking that a "share my run to Strava" request uses the export tool and does not call `get_training_session_track` to hand-build a file.

- [ ] **Step 5: Verify everything**

```bash
~/go/bin/golangci-lint run ./...
CGO_ENABLED=0 go test -count=1 ./...
make skill
cd docs && npm ci && npm run build
```

Expected: lint clean; all tests pass; `bin/polar-flow.skill` built; docs build with no broken-link errors. If `claude plugin validate .` is available, run it too. If the docs build fails only because the `d2` binary is missing, report that instead of working around it.

- [ ] **Step 6: Commit** `docs: document privacy-sanitised GPX export`

---

## Task dependencies

```
1 → 2 → 3 ─┐
1 → 4 ─────┤
1 → 5 ─────┼→ 8 → 9
6 → 7 ─────┘
```

Tasks 4, 5 and 6 can run in parallel once Task 1 is merged; Task 3 needs Task 2.
