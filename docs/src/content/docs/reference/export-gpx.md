---
title: GPX export
description: The export_training_session_gpx tool, its result and report fields, its error messages, the download route, and every key of the privacy policy file.
sidebar:
  order: 6
---

`export_training_session_gpx` turns one recorded session into a GPX file that
has already been cleaned against a **privacy policy** kept on the server: the
points inside your privacy zones are gone, the sensor channels you did not
choose to keep are gone, and the file carries no device metadata. The file is
handed out by a short-lived download link (and optionally written to a
directory), never inline in the chat.

The tool exists only when the server was started with `PRIVACY_POLICY_PATH`
pointing at a valid policy file. Without it there is no export tool, no
download route and no way to get an unsanitised file out of this path. For a
walkthrough see [Export a session as a private GPX file](/polar-flow-mcp/guides/private-gpx-export/);
for what the sanitiser does and does not protect, see
[Track privacy](/polar-flow-mcp/explanation/track-privacy/).

## `export_training_session_gpx`

Read-only towards Polar Flow and non-destructive, so it does not ask for
confirmation. The policy cannot be seen or changed from the call: there are no
policy arguments.

| Argument | Type | Default |
|----------|------|---------|
| `session_id` | integer ≥ 1 — the id from `list_training_sessions` | required |
| `exercise_id` | integer ≥ 1 — exercise of a multi-sport session | the first exercise |

```json
{"session_id": 9000000001}
```

### Result

The result has two parts: a one-paragraph **text summary** and the same data
as **structured JSON**. The file itself is never part of the result.

```json
{
  "type": "session_export",
  "session_id": 9000000001,
  "exercise_id": 9000000101,
  "file": {
    "name": "session-9000000001.gpx",
    "mime_type": "application/gpx+xml",
    "size_bytes": 284113,
    "sha256": "<64 hex characters>",
    "expires_at": "2026-12-07T18:42:00Z",
    "download_url": "https://polar.example.com/exports/<id>/session-9000000001.gpx",
    "path": "/exports/session-9000000001.gpx"
  },
  "report": {
    "points_in": 3611, "points_out": 3340,
    "distance_in_m": 10240.5, "distance_out_m": 9480.2,
    "duration_in_s": 3683, "duration_out_s": 3402,
    "zones_hit": ["zone-a"],
    "head_trimmed_m": 402.7, "tail_trimmed_m": 357.6,
    "interior_cuts": 0,
    "loop_attempted": true, "loop_closed": true,
    "stripped": ["hr", "cadence", "power"],
    "start_shift_s": 0
  }
}
```

The matching text summary:

```text
Exported session 9000000001 as session-9000000001.gpx (284113 bytes): 3340 of
3611 points kept, 9480.2 m of 10240.5 m. Zones removed: zone-a. Loop closed: yes.
Download with: curl -fsSLo session-9000000001.gpx 'https://polar.example.com/exports/<id>/session-9000000001.gpx'
— the link expires at 2026-12-07T18:42:00Z. Also written to /exports/session-9000000001.gpx.
```

"Zones removed" reads `none` when no zone was hit, and "Loop closed" reads
`not applicable` when no loop was attempted. The download and "Also written
to" sentences appear only when that delivery path is configured.

#### `file`

| Field | Meaning |
|-------|---------|
| `name` | `session-<session_id>.gpx`, or `session-<session_id>-<exercise_id>.gpx` when `exercise_id` was passed. |
| `mime_type` | Always `application/gpx+xml`. |
| `size_bytes` | Size of the GPX file in bytes. |
| `sha256` | SHA-256 of the file, lowercase hex. |
| `expires_at` | When the download link stops working, ISO 8601 in UTC (`EXPORT_TTL` after the export). |
| `download_url` | Present on the HTTP transport when a base URL is configured (`EXPORT_BASE_URL`, else `OAUTH_PUBLIC_URL`). A plain `GET` with no credentials; can be fetched any number of times until `expires_at`. |
| `path` | Present when `EXPORT_DIR` is set: where the server also wrote the file (mode `0600`). |

The id inside `download_url` is the only thing protecting the file — treat the
link as a secret until it expires.

#### `report`

The report never contains coordinates, so it is safe to show in chat.
Distances are haversine metres rounded to 0.1 m.

| Field | Unit | Meaning |
|-------|------|---------|
| `points_in` | count | GPS points read from the session. |
| `points_out` | count | GPS points written to the file. |
| `distance_in_m` | metres | Length of the whole recorded track. |
| `distance_out_m` | metres | Length of the exported track, counted within each segment only (the gaps where a zone was cut out are not counted). |
| `duration_in_s` | seconds | Time from the first to the last recorded point. |
| `duration_out_s` | seconds | Time from the first to the last exported point. |
| `zones_hit` | names | Zones that removed a point or that a line between two kept points crossed, in policy file order. `[]` when none. |
| `head_trimmed_m` | metres | Recorded path from the first recorded point to the first exported point. |
| `tail_trimmed_m` | metres | Recorded path from the last exported point to the last recorded point. |
| `interior_cuts` | count | Places in the middle of the activity where the track was split because it passed through a zone. |
| `loop_attempted` | boolean | `true` when `close_loop` is on and the first and last recorded points lie in the same zone. |
| `loop_closed` | boolean | `true` when a pair of recorded points was found to close that loop; `false` leaves a plain trim. |
| `stripped` | channels | Sensor channels removed by the policy, a subset of `hr`, `cadence`, `power`, `elevation` in that order. `[]` when everything is kept. |
| `start_shift_s` | seconds | How far all times were shifted by `start_rounding_min`; always ≤ 0, `0` when rounding is off. |

### The GPX file

- GPX 1.1, one `<trk>`, one `<trkseg>` per segment (a zone cut starts a new
  segment). The track's `<type>` is the session's sport category (`run`,
  `cycle`, `swim`, … — the same key `sport_category` carries elsewhere); there
  is no `<name>`, no `<metadata>`, author, device or bounds.
- Positions to 7 decimals, `<time>` in UTC to the second, `<ele>` to 0.1 m.
- Elevation comes from the watch's barometric altitude series when it recorded
  one, otherwise from the GPS fix's own altitude.
- Kept heart rate and cadence are written as Garmin `TrackPointExtension` v1
  (`gpxtpx:hr`, `gpxtpx:cad`); kept power as `<power>` under `<extensions>`.
  A channel that is stripped leaves no trace in the file.
- Every point in the file is a point the watch recorded; nothing is
  interpolated or invented. The only change to a kept point is the uniform
  start-time shift.

### Errors

Each of these is a tool error; no file is stored or written when one occurs.

| Message | Cause |
|---------|-------|
| `no delivery path configured: set EXPORT_BASE_URL (HTTP transport) or EXPORT_DIR` | Neither a download URL nor an export directory is available. Checked before anything is fetched from Polar. |
| `session_id is required (a positive integer id)` and similar | A missing or malformed argument; nothing is fetched. |
| `No session with id <id>.` | The session does not exist. |
| `exercise_id <id> is not part of session <id>` | The exercise id does not belong to that session. |
| `Session <id> has no GPS track for exercise <id> (manually entered sessions and indoor sports have none).` | Nothing to export. |
| `this session has no UTC offset, so its times cannot be exported` | Polar did not return the session's UTC offset, so its times cannot be placed correctly. |
| `nothing left outside the privacy zones` | Fewer than two points remain after the zones are cut. |
| `export is <n> bytes, over the 33554432-byte limit` | The file is larger than the store's 32 MiB cap. |

## Download route

`GET` (and `HEAD`) `/exports/{id}/{filename}` on the HTTP transport, mounted
only when the export tool is registered. It sits **outside** the inbound
authentication (`MCP_API_KEY` or OAuth): the 256-bit random id is the
authorisation.

- Response headers: `Content-Type: application/gpx+xml`,
  `Content-Disposition: attachment; filename="…"`, `Cache-Control: no-store`,
  `X-Content-Type-Options: nosniff`. Range requests work.
- An unknown id, an expired id and a wrong filename all get the same bare
  `404`, never a redirect or sign-in page.
- The path is logged as `/exports/…`; the id never appears in the logs.
- Exports are kept in memory only and are lost on restart. The store holds at
  most 20 files and 32 MiB in total; the oldest export is dropped first.
- Expired exports are swept once a minute. With `EXPORT_DIR` set, the same
  sweep deletes regular files named `session-*.gpx` in that directory once
  they are older than `EXPORT_TTL`.

## Configuration

| Variable | Default | Description |
|----------|---------|-------------|
| `PRIVACY_POLICY_PATH` | *(unset → feature off)* | Path to the policy file below. Setting it registers the tool. An unreadable or invalid file stops the server at startup; a file readable by group or other logs a warning. |
| `EXPORT_BASE_URL` | `OAUTH_PUBLIC_URL` when set | Origin download links are built on: `http` or `https`, scheme and host only (no path). HTTP transport only. |
| `EXPORT_DIR` | *(unset)* | Directory each export is also written to. Created with mode `0700` when missing. |
| `EXPORT_TTL` | `10m` | How long a link stays valid, as a Go duration (`10m`, `1h`); 1–60 minutes. |

`EXPORT_BASE_URL`, `EXPORT_DIR` and `EXPORT_TTL` are validated at startup even
when `PRIVACY_POLICY_PATH` is unset. See
[Environment variables](/polar-flow-mcp/reference/environment-variables/#gpx-export).

## Policy file

A strict JSON object. Unknown keys, trailing data, missing required keys and
out-of-range values stop the server at startup with an error naming the field
(for example `policy: zones[0].radius_m: must be within 50–20000`). Errors
never quote coordinates.

```json
{
  "salt": "replace-with-a-long-random-string",
  "zones": [
    { "name": "zone-a", "around": { "lat": 45.0, "lon": 7.0 }, "radius_m": 500 },
    { "name": "zone-b", "polygon": [[45.1, 7.1], [45.1, 7.11], [45.11, 7.11], [45.11, 7.1]] }
  ],
  "keep": ["elevation"],
  "close_loop": true,
  "join_tolerance_m": 15,
  "max_extra_trim_m": 1000,
  "start_rounding_min": 0
}
```

| Key | Type | Default | Rules |
|-----|------|---------|-------|
| `salt` | string | — | Required (non-empty) when any zone uses `around`. Keeps the derived zone shape secret and fixed: changing it reshapes every `around` zone. |
| `zones` | list | — | **Required.** An empty list is refused unless `allow_no_zones` is `true`. |
| `allow_no_zones` | boolean | `false` | Set to `true` to accept an empty `zones` list (strip sensors only). |
| `keep` | list of strings | `["elevation"]` | Sensor channels to keep, any of `hr`, `cadence`, `power`, `elevation`; everything else is stripped. `[]` strips all four. |
| `close_loop` | boolean | `true` | Try to close a loop that starts and ends in the same zone. |
| `join_tolerance_m` | number, metres | `15` | 5–50. How close the two recorded points that close a loop must be. |
| `max_extra_trim_m` | number, metres | `1000` | 0–5000. How much extra track, beyond the zone cut, each end may lose to close a loop. |
| `start_rounding_min` | integer, minutes | `0` | 0–1440. `0` keeps real times; `N` shifts every time back so the start falls on a multiple of `N` minutes counted from midnight UTC. |

Each entry of `zones` has a `name` and **exactly one** of `around` or
`polygon`:

| Key | Rules |
|-----|-------|
| `name` | Required, unique within the file. Shown in `zones_hit`, so pick a neutral name. |
| `around` | `{"lat": …, "lon": …}` in decimal degrees (lat −85–85, lon −180–180). The server derives an irregular polygon around it — see [How zones are derived](/polar-flow-mcp/explanation/track-privacy/#how-a-zone-is-drawn). Needs `radius_m` and a `salt`. The point must be at least 2.5 × `radius_m` from the ±180° meridian, so the derived polygon cannot reach it; otherwise the policy fails to load. |
| `radius_m` | Metres, 50–20000. Only valid with `around`. |
| `polygon` | At least three `[lat, lon]` pairs, used exactly as given. List the vertices in order around the zone: a polygon whose edges cross (or touch away from a shared corner) is rejected. The vertices must not all lie on one line. Must not cross the ±180° meridian — it would be read as spanning nearly the whole latitude band and cut far too much. |
