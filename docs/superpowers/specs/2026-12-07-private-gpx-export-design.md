# Privacy-sanitised GPX export — design

Status: draft for approval · 2026-12-07

## Intent

Sharing a recorded session on Strava (or any platform) hands over health data,
home and work locations, and daily habits. Strava's privacy zones only hide
points from other users; Strava still receives and stores them.

This work lets a Polar session leave the server as a GPX file from which that
information has already been removed, so nothing sensitive reaches the
destination at all. An agent with a shell (Claude Code, Open WebUI with Open
Terminal) can then fetch the file and upload it wherever the user wants.

It is built as two separable parts:

1. A **sanitiser library** with no Polar, Strava or MCP knowledge, that will
   later be extracted into its own Go module with a CLI.
2. An **MCP tool** in this server that exports one session through the library
   and delivers the file by a short-lived download URL.

## Goals

- A sanitised GPX never contains a point inside a configured privacy zone, nor
  any stripped sensor value, nor device metadata.
- For a loop that starts and ends in the same zone, the output is a closed loop
  made only of really recorded points (no fabricated track).
- Zone geometry does not point back at the protected address: not centred on
  it, not a circle, and identical across every export.
- The privacy policy lives in a server-side file. Zone coordinates never appear
  in tool arguments, tool results, or logs.
- The file is retrievable by a plain unauthenticated HTTP client (e.g. `curl`
  in an agent's shell) through a short-lived, unguessable URL, without the file
  passing through the model's context.
- The library is importable on its own: standard library only, no imports from
  the rest of this module.

## Non-goals (v1)

- Uploading to Strava or any other platform. The server stays Polar-only.
- TCX or FIT output. GPX 1.1 only.
- Bridging a cut with a routed or straight synthetic segment.
- A download button in an MCP App UI, and the resource template it would read
  from (planned follow-up; the export store is designed so both can be added
  without rework). Reason for deferring the template: the server sets
  `WithCacheHints(5 min, public)` on the premise that every resource read is
  identical for every caller. A private, expiring export breaks that premise,
  and that decision is listed in `CLAUDE.md` as not to be revisited without
  discussion.
- Shipping the CLI binary. Only the library API it will need.
- Per-call policy overrides from the model.

## Anti-goals

- Emitting an unsanitised file through this path, including on
  misconfiguration. Every failure mode fails closed.
- A fabricated point anywhere in the output.
- Zone coordinates reaching chat or logs.
- The download token reaching logs. (It necessarily appears in the tool result:
  that is how the agent or the user gets the link.)

## Constraints

- Go 1.26, `CGO_ENABLED=0`, no new third-party dependencies for the library.
- `mcp-go` v1.6.0. Both transports: stdio and Streamable HTTP.
- Repo conventions in `CLAUDE.md` apply to the tool: canonical units
  (`*_s`, `*_m`), strict argument accessors from `internal/mcp/args.go`,
  `runValidationCases` tables, rich tool description with a worked example,
  docs and skill kept in sync.
- Flow's session start time is local wall-clock without an offset; GPX needs
  UTC. See "Open items for the builder".

## Approaches

### File delivery

| Approach | Trade-off | Decision |
|---|---|---|
| **Short-lived download URL** | Works for any agent with a shell and for a human clicking it; needs one token-authorised route and a base-URL setting. | **Picked (user decision): first-class output.** It is the only mechanism that lets an agent automate fetch-then-upload in both Claude Code and Open WebUI with Open Terminal. |
| Download button in an MCP App UI | Only path that saves to the user's device in plain chat on both Claude and Open WebUI; needs a click, so not automatable. | Deferred to a follow-up. |
| MCP `resource_link` / resource template | Spec-clean, but reported dropped by Claude and silently dropped by Open WebUI 0.13.5. It also conflicts with this server's public cache hints (see below). | Deferred with the app button, which is its only real consumer. |
| Inline file content | A ~300 KB GPX exceeds host tool-result limits. | Rejected. |

Background: `reports/MCP resource link file downloads.md` and
`reports/Strava MCP connectors file upload.md`.

### Closing the loop

| Approach | Trade-off | Decision |
|---|---|---|
| **Cut where the outbound and inbound legs already overlap** | Only real points; loses a little extra track; does nothing when the two legs never meet outside the zone. | **Picked (user decision).** |
| Bridge along real roads | Looks credible but is fabricated, and needs a self-hosted router or offline map data. | Rejected for v1. |
| Straight-line bridge | Fabricated, cuts through buildings. | Rejected. |

When no overlap exists, the ends are left open (plain trim). The user agreed to
this over inventing a path.

## Part 1 — sanitiser library

Location: `internal/trackprivacy/` *(builder's call on the final name; it must
read sensibly as a standalone module)*.

Isolation rule: the package and its subpackages import the standard library
only. A test enforces this (e.g. inspecting `go list -deps` or parsing imports).

### Data model

```go
type Activity struct {
    Sport  string    // free-form, written to GPX <type>; may be empty
    Name   string    // optional, written to <name>; empty by default
    Points []Point   // chronological
}

type Point struct {
    Time      time.Time // UTC, absolute
    Lat, Lon  float64   // WGS84 degrees
    EleM      *float64
    HR        *int      // bpm
    Cadence   *int
    PowerW    *int
    // Segment boundary: true when this point starts a new track segment.
    NewSegment bool
}
```

### API

```go
func LoadPolicy(r io.Reader) (*Policy, error) // strict JSON, validated
func (p *Policy) Sanitize(a Activity) (Activity, Report, error)
func ReadGPX(r io.Reader) (Activity, error)
func WriteGPX(w io.Writer, a Activity) error
```

`Sanitize` is pure and deterministic: same policy and input give byte-identical
output.

### Policy file (JSON)

```json
{
  "salt": "long-random-string",
  "zones": [
    { "name": "home", "around": { "lat": 46.5191, "lon": 6.6323 }, "radius_m": 500 },
    { "name": "work", "polygon": [[46.52, 6.56], [46.523, 6.56], [46.523, 6.566], [46.52, 6.566]] }
  ],
  "keep": [],
  "close_loop": true,
  "join_tolerance_m": 15,
  "max_extra_trim_m": 1000,
  "start_rounding_min": 0
}
```

- `zones[].around` + `radius_m`: the library derives a polygon from it (below).
  `zones[].polygon`: used exactly as given (`[lat, lon]` pairs, ≥ 3 vertices).
  Exactly one of the two per zone.
- `zones[].around.lat` must be within ±85°, and the point at least
  `2.5 × radius_m` from the ±180° meridian; otherwise the policy fails to load
  (error naming `zones[i].around…`).
- `zones[].polygon` vertices must be listed in order around the zone: a polygon
  whose edges cross is rejected (`.polygon: edges cross; …`), since even-odd
  containment would leave holes. It must not cross the ±180° meridian (it would
  be read as covering nearly the whole latitude band, cutting too much rather
  than too little; not checked, documented).
- `zones` is a required key. An empty list is rejected unless the file also
  sets `"allow_no_zones": true` (for a user who only wants sensors stripped).
  This keeps a truncated or half-written file from exporting a full track.
- `salt`: required when any zone uses `around`.
- `keep`: sensor fields to retain, subset of `["hr", "cadence", "power",
  "elevation"]`. Default: `["elevation"]`. Everything not listed is stripped.
  *(My call: strip-by-default, so a new sensor field added later is never
  leaked by an old policy file.)*
- `close_loop`, `join_tolerance_m` (default 15, range 5–50),
  `max_extra_trim_m` (default 1000, range 0–5000).
- `start_rounding_min`: 0 keeps real times; N > 0 shifts the whole activity so
  its start falls on a multiple of N minutes (rounded down). Range 0–1440.
- Unknown keys, missing required keys, out-of-range values, invalid
  coordinates, self-evidently degenerate polygons, and duplicate zone names are
  errors naming the field.

### Derived zone polygon

For an `around` zone the library builds an irregular polygon such that:

- It is a deterministic function of `salt`, the zone name, the point and the
  radius (e.g. HMAC-SHA256 as the randomness source). No other input, no clock.
- The protected point is inside it, at least `0.3 × radius_m` from every edge.
- The polygon's area centroid is at least `0.25 × radius_m` away from the
  protected point, in a salt-determined direction.
- 8–12 vertices, with vertex distances from the polygon's area centroid
  varying between `0.8 ×` and `1.25 × radius_m`; simple (non-self-intersecting).

The exact construction is the builder's; these invariants are tested, including
across many salts. Every invariant is also checked on each finished candidate
polygon: a candidate that fails is discarded and the next one is drawn from the
same salted stream. If no candidate passes within a bounded number of draws,
the policy fails to load; an unchecked polygon is never used.

The construction works in an equirectangular frame that does not wrap, so a
zone whose polygon could leave the valid range fails to load at once, before
any candidate is drawn: every accepted vertex lies within `2.5 × radius_m` of
the protected point (the point is inside the polygon, so within `1.25 ×
radius_m` of the centroid, as is every vertex), and the zone is rejected unless
that reach stays clear of the poles and of ±180°. As a second guard, each
candidate is also rejected unless every vertex is finite and within ±90° /
±180°.

### Sanitisation steps, in order

1. **Validate input.** Points chronological, coordinates valid; otherwise error.
2. **Zone removal.** Drop every point inside any zone. A segment between two
   consecutive points is treated as inside if either endpoint is inside (no
   interpolated boundary points are created — that would be fabrication).
   A run of removed points in the *middle* of the activity starts a new track
   segment at the next kept point (`NewSegment`). *(My call: interior passes
   through a zone are cut too; Strava's own zones do not do this.)*
   When two consecutive kept points are both outside but the straight line
   between them crosses a zone (pause, GPS dropout, sparse fixes), no point is
   removed or added, but the second point starts a new segment, so no line is
   drawn through the zone. This counts as an interior cut.
3. **Loop closing**, when `close_loop` is true and the activity's first and
   last original points were inside the **same** zone:
   - Let `H` be the kept points after the head cut and `T` those before the
     tail cut, each limited to `max_extra_trim_m` of path length from its cut.
   - Find the pair `(h ∈ H, t ∈ T)` with haversine distance ≤
     `join_tolerance_m` that minimises the total path length trimmed
     (head-cut→h plus t→tail-cut). Ties: the pair with the smaller distance.
   - If found, drop everything before `h` and after `t`. The output starts at
     `h` and ends at `t`; no point is added or moved.
   - If none is found, leave the plain trim and report `loop_closed: false`.
   - Not attempted when only one end is in a zone, or the ends are in
     different zones.
4. **Strip sensors** not in `keep`.
5. **Re-time.** Apply `start_rounding_min` as one uniform shift. Gaps between
   points (pauses, removed interior runs) are preserved as recorded.
6. **Empty result.** If fewer than 2 points remain, return an error (`nothing
   left outside the privacy zones`), never an empty file.

### Report

Returned alongside the activity and safe to show in chat — it contains **no
coordinates**:

```go
type Report struct {
    PointsIn, PointsOut       int
    DistanceInM, DistanceOutM float64 // haversine, per segment
    DurationInS, DurationOutS int
    ZonesHit                  []string // zone names
    HeadTrimmedM, TailTrimmedM float64
    InteriorCuts              int
    LoopAttempted, LoopClosed bool
    Stripped                  []string
    StartShiftS               int
}
```

### GPX

- **Write:** GPX 1.1, one `<trk>`, one `<trkseg>` per segment, `<time>` in UTC
  (`2006-01-02T15:04:05Z`), `<ele>` when present. HR and cadence, when kept, go
  in Garmin `TrackPointExtension` v1 (`gpxtpx:hr`, `gpxtpx:cad`); power as
  `<power>` in `<extensions>`. `creator` is a fixed neutral string; no
  `<metadata>` author, device, link or bounds. Coordinates at 6–7 decimals.
- **Read:** accepts what `WriteGPX` produces plus common exports (multiple
  `trk`/`trkseg`, the same extensions). Points without a `<time>` are an error
  for sanitisation purposes.
- `WriteGPX(ReadGPX(x))` round-trips the model.

## Part 2 — server integration

### Configuration

| Variable | Meaning |
|---|---|
| `PRIVACY_POLICY_PATH` | Path to the policy JSON. **The export tool is registered only when this is set.** An unreadable or invalid file is a startup error. A file readable by group/other logs a warning (new behaviour; nothing in the repo does this today). |
| `EXPORT_BASE_URL` | Origin the download URL is built on (e.g. `https://polar.example.com`, or an internal Docker address the agent's shell can reach). Defaults to `OAUTH_PUBLIC_URL` when that is set. HTTP transport only. |
| `EXPORT_DIR` | Optional directory. When set, each export is also written there (`0600`) and the result carries its `path`. This is the delivery path for stdio, and an alternative for HTTP when the agent's shell shares a volume. Files are removed on expiry, best effort. |
| `EXPORT_TTL` | Lifetime of an export. Default 10 min, range 1–60 min. |

If neither a base URL nor `EXPORT_DIR` yields a delivery path, the tool still
registers but returns an error explaining which variable to set (it does not
sanitise and then discard).

### Adapter (Polar → `Activity`)

New mapper in `internal/convert` (the only place that knows both sides):
from `gen.SessionDetails` and an exercise id, build an `Activity` at **full
resolution** (no down-sampling) from the `COORDINATE` fixes, joining HR,
cadence, power and altitude series by time offset. `Sport` comes from
`convert.SportCategory`.

### Export store

One in-memory store shared by every delivery path (today the URL; later the
app button and resource template):

- Entry: bytes, filename, MIME (`application/gpx+xml`), SHA-256, created and
  expiry time. Id: 32 bytes from `crypto/rand`, base64url.
- TTL from `EXPORT_TTL`; caps of 20 entries and 32 MiB total, oldest evicted.
- Readable any number of times until expiry (agents retry and resume).
- Clock injected for tests. Lost on restart, by design.

### Tool: `export_training_session_gpx`

- Args: `session_id` (required), `exercise_id` (optional, default first
  exercise — same semantics as `get_training_session_track`). No policy
  arguments.
- Read-only towards Polar and non-destructive, so no confirmation prompt.
- Errors (as tool errors, before/without creating an export): unknown session,
  no GPS track, nothing left after sanitising, no delivery path configured.
- Result: a text block and structured JSON.

```json
{
  "type": "session_export",
  "session_id": 123, "exercise_id": 456,
  "file": {
    "name": "session-123.gpx",
    "mime_type": "application/gpx+xml",
    "size_bytes": 284113,
    "sha256": "…",
    "expires_at": "2026-12-07T18:42:00Z",
    "download_url": "https://polar.example.com/exports/<id>/session-123.gpx",
    "path": "/exports/session-123.gpx"
  },
  "report": { "points_in": 3611, "points_out": 3340, "distance_in_m": 10240,
              "distance_out_m": 9480, "zones_hit": ["home"],
              "loop_attempted": true, "loop_closed": true, "stripped": ["hr","cadence","power"] }
}
```

`download_url` and `path` are each present only when configured. The text
block states the same summary in one or two sentences and tells an agent how to
fetch the file (`curl -fsSLo <name> '<url>'`), and that the link expires.

The tool description documents the report fields, units, the expiry, and that
the policy is server-side and cannot be changed from the call.

### Download route

`GET` and `HEAD` `/exports/{id}/{filename}` on the existing mux, **outside**
the inbound auth middleware; the id is the authorisation.

- Served with `http.ServeContent` (range requests work), `Content-Type:
  application/gpx+xml`, `Content-Disposition: attachment; filename=…`,
  `Cache-Control: no-store`, `X-Content-Type-Options: nosniff`.
- Unknown id, expired id, or filename mismatch: the same bare `404`. No
  redirect, no sign-in page.
- The id must not be logged: `withHTTPLogging` currently logs the path, so the
  export path is redacted to `/exports/…` there.
- Mounted only on the HTTP transport and only when the export tool is
  registered.

## Testing

- **Library (table-driven, synthetic tracks):** zone removal with circle-derived
  and explicit polygons; interior cut makes a new segment; loop closes on a
  shared street; loop stays open on disjoint legs; out-and-back; one-way
  (single end in zone); ends in two different zones; `max_extra_trim_m`
  respected; sensor stripping and `keep`; start rounding; fewer than 2 points
  left → error; determinism (same input twice → identical bytes).
- **Invariants over generated tracks:** no output point lies inside any zone;
  every output point is identical to some input point except for the uniform
  time shift; stripped fields are absent from the written GPX text.
- **Derived polygon:** the four invariants above hold across many salts and
  radii; same inputs → same polygon; different salt → different polygon.
- **GPX:** round-trip; golden file for the writer; reader on a third-party
  style fixture.
- **Policy loading:** a validation table covering every rule, each error naming
  the field.
- **Isolation:** the standard-library-only import test.
- **Store:** expiry and eviction with an injected clock; multi-read.
- **Route:** headers; range request; identical 404 for unknown/expired/wrong
  filename; log line contains no id; route absent on stdio.
- **Tool:** handler tests against the `httptest` Flow fake
  (`internal/mcp/fakeflow_test.go`), `runValidationCases` for the arguments
  asserting nothing reached the fake on bad input, and the error cases above.
- A test asserts zone coordinates from the policy appear nowhere in the tool
  result. (The download id does appear there, by design.)
- Line-crossing case: two outside points whose connecting line crosses a zone
  produce a segment split and no added point.

## Documentation

Per the repo checklist: `README.md`, `CLAUDE.md` (tools table, a "critical
decision" row for the token-authorised export route and for fail-closed
registration), the docs site (reference for the tool and env vars; a how-to
for writing a policy file and for the Open Terminal / Claude Code fetch flow;
an explanation page on what is and is not protected), and one cross-tool
workflow line in `skill/polar-flow/` with an eval in `skill/evals/`.

The explanation page states the accepted limits plainly:

- One-way activities are trimmed at one end only and not closed.
- After many exports the zone's outline becomes inferable from cut points; the
  zone must be large enough to contain many plausible addresses.
- The recurring cut point shows which street leads toward the zone.
- The destination platform's terms are the user's concern. Strava's API terms
  reportedly restrict third-party MCP/AI use; this was not verified from the
  terms themselves.

## Open items for the builder

1. **UTC start time.** `convert` parses the exercise start as local wall-clock
   (`parseLocal`). Find the session's UTC offset in the details response
   (`timezoneOffsetInMilliseconds` exists on `PeriodTime` in the generated
   client; confirm what the session/exercise payload carries, checking the
   vendored spec and a live or recorded response). If no offset is available,
   stop and report rather than guess — a wrong offset misplaces the activity
   in time on the destination.
2. **Sample alignment.** Confirm how HR/cadence/power/altitude series are
   indexed in time relative to `COORDINATE` fixes (recording interval, pauses)
   and join on time, not on index, unless they are proven index-aligned.
3. **GPX `<type>` values.** Pick plain values per sport category
   (`running`, `cycling`, …). Whether a given platform reads them is not
   verified and is not a requirement.

## Decisions made on the user's behalf (review these)

- Sensors are stripped by default; only elevation is kept unless `keep` says
  otherwise.
- Interior passes through a zone are cut, splitting the track into segments.
- The export tool exists only when a policy file is configured; there is no
  raw (unsanitised) export.
- Policy is JSON (standard library), not YAML.
- The MCP App download button and the resource template are both deferred.
- A policy with no zones needs an explicit `"allow_no_zones": true`.
- A line between two kept points that crosses a zone splits the track there.
- `EXPORT_DIR` is included as the stdio delivery path.
- Default lifetime 10 minutes; ids are 256-bit; downloads are multi-use until
  expiry.
- Library package name `internal/trackprivacy`.
