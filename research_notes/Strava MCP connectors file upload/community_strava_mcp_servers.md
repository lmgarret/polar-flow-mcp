# Community / open-source Strava MCP servers and how they upload activity files

Observed 2026-12-07. Method: GitHub search API (star counts, push dates), then shallow `git clone` of each repository and reading the source at HEAD. Star counts are the values the GitHub search API returned on 2026-12-07. Everything marked "code" was read in the repository source, not a README. Not reachable from this session: api.npmjs.org, npmjs.com (403), glama.ai, pulsemcp.com, support.strava.com (not resolvable), and the GitHub REST API for individual repos (so issue/PR lists come from the search API plus two fetched PR pages).

## Which Strava MCP servers meet the "established" bar?

### Takeaway
Only one Strava-specific community server clears the bar (about 50+ stars with 2026 commits): `r-huijts/strava-mcp` at 511 stars, and it has no upload tool. Every other Strava MCP repo has 26 stars or fewer; the ones that do implement file upload have 0 to 26 stars.

### Cited Findings
- GitHub search for `strava mcp in:name,description` sorted by stars (2026-12-07) returns: r-huijts/strava-mcp 511 (TypeScript, MIT, pushed 2026-12-07); kw510/strava-mcp 26 (TypeScript, MIT, pushed 2025-04-14); tomekkorbak/strava-mcp-server 25 (Python, MIT, pushed 2025-06-05); MariyaFilippova/mcp-strava 22 (Kotlin, no licence detected, pushed 2026-07-24); gabeperez/strava-mcp 19 (TypeScript, MIT, pushed 2026-12-04); colinfrisch/chathletique-mcp 16; pete-builds/strava-mcp-vault 11; wernerpe/mcpacer 11; eddmann/strava-mcp 9 (Python, MIT, pushed 2026-05-20); everything else 6 or fewer — [GitHub search](https://github.com/search?q=strava+mcp+in%3Aname%2Cdescription&type=repositories&s=stars&o=desc)
- r-huijts/strava-mcp: owner r-huijts, TypeScript, MIT, first commit in the clone history 2025-09-17 (clone was depth 50, so the repo is older), latest commit 2026-12-07 (merge of PR #99), tags v1.3.0 (2026-12-05), v1.4.0 (2026-12-06), v1.5.0 (2026-12-07) — [repo](https://github.com/r-huijts/strava-mcp), [CHANGELOG](https://github.com/r-huijts/strava-mcp/blob/main/CHANGELOG.md)
- r-huijts npm package is `@r-huijts/strava-mcp-server` version 1.5.0, MIT, Node >= 18, bin `strava-mcp-server` — [package.json](https://github.com/r-huijts/strava-mcp/blob/main/package.json)
- r-huijts ships a `server.json` for the official MCP registry (name `io.github.r-huijts/strava-mcp`, transport `stdio`), but a registry search for "strava" on 2026-12-07 returned 27 entries and none was r-huijts; the entries were ai.com.mcp/strava (hosted, streamable HTTP), ai.softskillsacademy/destrava, dev.cotlet/strava (hosted), io.github.ArjanLig/strava-mcp (PyPI `strava-training-mcp`), io.github.davidmosiah/strava-mcp (npm `strava-mcp-unofficial`), io.github.ljcl/strava-mcp (OCI image, 15 versions up to 3.0.0), io.github.millerchou/strava-mcp-bridge — [server.json](https://github.com/r-huijts/strava-mcp/blob/main/server.json); [registry search](https://registry.modelcontextprotocol.io/v0/servers?search=strava&limit=50)
- Star counts of the registry-listed repos (2026-12-07): davidmosiah/strava-mcp 3, ArjanLig/strava-mcp 1, mcp-com-ai/hapimcp 1, ljcl/strava-mcp 0, millerchou/strava-mcp-bridge 0, cotlet-connect/strava-mcp 0 — [GitHub search](https://github.com/search?q=repo%3Aljcl%2Fstrava-mcp+repo%3Adavidmosiah%2Fstrava-mcp&type=repositories)
- r-huijts is listed on mcp.so and Glama (search-result level only; pages not opened) and on several smaller directories (mcpservers.org, LobeHub, MCP Playground) — [mcp.so](https://mcp.so/server/strava-mcp); [Glama](https://glama.ai/mcp/servers/r-huijts/strava-mcp/schema); [mcpservers.org](https://mcpservers.org/servers/r-huijts/strava-mcp)
- Strava itself launched an official hosted MCP connector at `https://mcp.strava.com/mcp` (rollout from 2026-06-01, subscribers only). r-huijts's README describes it as "hosted by Strava and gives read-only access from Claude and Gemini"; search-result text of Strava's support page says "The MCP is read-only, and it cannot upload or edit activities." — [r-huijts README](https://github.com/r-huijts/strava-mcp/blob/main/README.md); [Strava support article](https://support.strava.com/en-us/articles/15401531-strava-mcp-connector) (page itself not fetched; quote is from a search snippet)

### Inferences
- The "established community Strava MCP" category is effectively a field of one. A comparison across "well-established servers" therefore has to either be about r-huijts alone or lower the bar and treat the long tail as evidence of conventions, not of adoption.
- Stars on the long tail are low partly because Strava's own connector arrived in June 2026 and absorbed the read-only use case (ljcl/strava-mcp explicitly repositioned as a write-capable supplement to it).

### Gaps
- npm weekly downloads for `@r-huijts/strava-mcp-server`: not obtained (api.npmjs.org and npmjs.com blocked). A third-party aggregator showed "0", which is not credible and is not used.
- PyPI download counts for any Python server: not obtained.
- Smithery and PulseMCP listings: not confirmed for any server (hosts unreachable; search found none).
- Whether r-huijts is in the official registry under a name the "strava" search does not match: unknown.

## Transport and auth setup of each server

### Takeaway
r-huijts is local stdio only, uses the user's own Strava API app, and requests no `activity:write`. The upload-capable long-tail servers all request `activity:write`; two are remote (Cloudflare Workers SSE; self-hosted streamable HTTP) and two are local stdio.

### Cited Findings
- r-huijts transport: `StdioServerTransport` only (code) — [src/server.ts](https://github.com/r-huijts/strava-mcp/blob/main/src/server.ts)
- r-huijts auth: user creates their own Strava API app (callback domain `localhost`); a `connect-strava` tool opens a local browser page on port 8111 (`REDIRECT_URI = http://localhost:8111/callback`); credentials and tokens saved to `~/.config/strava-mcp/config.json` (mode 0600 since v1.4.0) — [src/auth/server.ts](https://github.com/r-huijts/strava-mcp/blob/main/src/auth/server.ts); [README](https://github.com/r-huijts/strava-mcp/blob/main/README.md); [CHANGELOG](https://github.com/r-huijts/strava-mcp/blob/main/CHANGELOG.md)
- r-huijts scopes (code): `const REQUIRED_SCOPES = 'profile:read_all,activity:read_all,activity:read,profile:write';` — no `activity:write` — [src/auth/server.ts](https://github.com/r-huijts/strava-mcp/blob/main/src/auth/server.ts)
- kw510/strava-mcp (26 stars, last commit 2025-04-14): remote, Cloudflare Workers with `workers-oauth-provider`, MCP served at `/sse`, DCR at `/register`, tokens in Workers KV; the operator deploys it themselves with their own Strava app. Scope string (code): `"read,read_all,profile:read_all,profile:write,activity:read,activity:read_all,activity:write"` — [src/index.ts](https://github.com/kw510/strava-mcp/blob/main/src/index.ts); [src/strava-handler.ts](https://github.com/kw510/strava-mcp/blob/main/src/strava-handler.ts); [README](https://github.com/kw510/strava-mcp/blob/main/README.md)
- justmytwospence/strava-mcp (0 stars, npm `@justmytwospence/strava-mcp` 4.13.0, PolyForm Noncommercial 1.0.0, last commit 2026-11-28): self-hosted Docker container, streamable HTTP at `http://<host>:8000/mcp` with bearer token or OAuth, DuckDB mirror; own Strava app; `DEFAULT_SCOPES = "read,activity:read_all,activity:write,profile:read_all"` — [README](https://github.com/justmytwospence/strava-mcp/blob/main/README.md); [src/auth.ts](https://github.com/justmytwospence/strava-mcp/blob/main/src/auth.ts)
- Stealinglight/StravaMCP (0 stars, Go, ISC, mark3labs/mcp-go; clone HEAD 2026-04-05, GitHub pushed_at 2026-06-15): upload tool description says "Requires activity:write permission" — [internal/tools/uploads.go](https://github.com/Stealinglight/StravaMCP/blob/main/internal/tools/uploads.go)
- Guutong/strava-mcp-kit (1 star, TypeScript, MIT, last commit 2026-05-07): env-var credentials (`STRAVA_CLIENT_ID + STRAVA_CLIENT_SECRET + STRAVA_REFRESH_TOKEN`), lists `activity:write` for "create, update, star, upload activities and segments" — [src/conventions.ts](https://github.com/Guutong/strava-mcp-kit/blob/main/src/conventions.ts)
- ljcl/strava-mcp (0 stars, MIT, v3.0.0, last commit 2026-11-29): streamable HTTP at `localhost:3000/mcp` (OCI image), optional `MCP_AUTH_TOKEN` bearer; positioned as supplement to the official connector — [README](https://github.com/ljcl/strava-mcp/blob/main/README.md)
- gabeperez/strava-mcp (19 stars): remote on Cloudflare Workers with per-user MCP URLs; scopes (code) `'profile:read_all,activity:read_all,activity:read'` — read-only — [src/auth.ts](https://github.com/gabeperez/strava-mcp/blob/main/src/auth.ts)
- eddmann/strava-mcp (9 stars, v1.0.0): stdio plus an HTTP/Lambda mode; `DEFAULT_SCOPES = "profile:read_all,activity:read_all,activity:read,profile:write"` — [src/strava_mcp/scripts/setup_auth.py](https://github.com/eddmann/strava-mcp/blob/main/src/strava_mcp/scripts/setup_auth.py)
- MariyaFilippova/mcp-strava (22 stars): scopes `"read_all,activity:read,activity:read_all,profile:read_all"` — [src/main/kotlin/Auth.kt](https://github.com/MariyaFilippova/mcp-strava/blob/master/src/main/kotlin/Auth.kt)
- tomekkorbak/strava-mcp-server (25 stars): token helper requests `read,activity:read,activity:read_all,profile:read_all`; four read tools only — [get_strava_token.py](https://github.com/tomekkorbak/strava-mcp-server/blob/main/get_strava_token.py); [server.py](https://github.com/tomekkorbak/strava-mcp-server/blob/main/src/strava_mcp_server/server.py)

### Inferences
- "Bring your own Strava API app" is universal among the open-source servers read; none ships a shared client id. This follows from Strava's per-app rate limits and athlete caps, though I did not find a server stating that reason.

### Gaps
- Stealinglight transport (stdio vs Lambda/HTTP) not confirmed from code; the README lines read were only badges.
- Hosted registry entries (ai.com.mcp/strava, dev.cotlet/strava, destrava) were not inspected for scopes or tools.

## Write tools, and is there a tool wrapping POST /uploads?

### Takeaway
r-huijts has only two Strava write tools (`star-segment`, `update-athlete-weight`) and no upload or create-activity tool. Four long-tail servers do wrap `POST /uploads`, each paired with a `GET /uploads/{id}` status tool that the model must call itself.

### Cited Findings
- r-huijts registered tool names (code, 25 found): explore-segments, export-route-gpx, export-route-tcx, format-workout-file, get-activity-details, get-all-activities, get-athlete-profile, get-athlete-shoes, get-athlete-stats, get-recent-activities, get-route, get-segment, get-segment-effort, get-server-version, list-athlete-clubs, list-athlete-routes, list-segment-efforts, list-starred-segments, star-segment, update-athlete-weight, check-strava-connection, connect-strava, disconnect-strava, get-activity-streams, get-segment-leaderboard (plus comments/kudoers/laps/photos/zones/gear tools in `src/tools/`) — [src/tools](https://github.com/r-huijts/strava-mcp/tree/main/src/tools)
- r-huijts: a grep of `src/` for `/uploads` or "upload" matches only `getActivityPhotos.ts` (photo metadata); the only non-OAuth mutating HTTP call is the `PUT` in `starSegment` plus the athlete-weight update — [src/stravaClient.ts](https://github.com/r-huijts/strava-mcp/blob/main/src/stravaClient.ts)
- r-huijts CHANGELOG lists the non-read-only tools as "`update-athlete-weight`, `star-segment`, `connect-strava`, `disconnect-strava` and the route export tools" — [CHANGELOG](https://github.com/r-huijts/strava-mcp/blob/main/CHANGELOG.md)
- justmytwospence (code): tool `strava_create_upload`, description "Upload an activity file (FIT, TCX, GPX) to create a new activity (one API request plus later status polls). Requires activity:write. Maximum decoded file size 25 MiB; canonical base64 only. Do not replay a lost response; reconcile first. Returns an upload ID for strava_get_upload." Input schema: `file_content` (string, base64, regex-validated, max 25 MiB decoded), `data_type` enum `fit | fit.gz | tcx | tcx.gz | gpx | gpx.gz`, optional `name`, `description`, `trainer` (bool), `commute` (bool), `external_id`. Handler builds `FormData` and calls `m.write("POST", "/uploads", formData)`. Companion `strava_get_upload { upload_id }` reads `/uploads/${upload_id}`. Other write tools: `strava_create_activity`, `strava_update_activity`, `strava_star_segment` — [src/tools/uploads.ts](https://github.com/justmytwospence/strava-mcp/blob/main/src/tools/uploads.ts); [src/tools/activities.ts](https://github.com/justmytwospence/strava-mcp/blob/main/src/tools/activities.ts)
- kw510 (code): tool `createUpload` ("Upload an activity"), schema `file: z.string({ description: "Base64 encoded file data" })`, optional `name`, `description`, `trainer`, `commute`, `data_type` (free string, optional), `external_id`; decodes with `atob`, posts multipart to `/uploads`. Companion `getUploadStatus { uploadId: number }`. Other write tools: `createActivity`, `updateActivity`, `deleteActivity`, `createRoute`, `starSegment`, `updateLoggedInAthlete` — [src/index.ts](https://github.com/kw510/strava-mcp/blob/main/src/index.ts); [src/strava-api.ts](https://github.com/kw510/strava-mcp/blob/main/src/strava-api.ts)
- Stealinglight (code): tool `strava_create_upload`, schema `file` (string, required, "Local file path to the activity file (.fit, .tcx, .gpx, or gzip compressed variants)"), optional `name`, `description`, `trainer`, `commute`, `data_type` (override; auto-detected from extension), `external_id`; handler does `os.Open(filePath)` and builds a multipart body. Companion `strava_get_upload { id }` — [internal/tools/uploads.go](https://github.com/Stealinglight/StravaMCP/blob/main/internal/tools/uploads.go)
- Guutong (code): tool `strava_create_upload`, "Upload an activity file (FIT/TCX/GPX, optionally gzipped) from a local path. Requires `activity:write` scope. In dry_run mode the file is NOT read — only the filename is used." Schema: `file_path` ("Absolute path to the activity file on disk."), `data_type` enum of the six formats, optional `name`, `description`, `external_id`, `trainer`, `commute`, plus a global `dry_run`. Companion `strava_get_upload_by_id { uploadId }` ("Poll until status is 'Your activity is ready.' or an error appears.") — [src/tools.ts](https://github.com/Guutong/strava-mcp-kit/blob/main/src/tools.ts)

### Inferences
- A paired `create_upload` / `get_upload` design mirroring Strava's two endpoints is the consistent shape; no server read here hides the polling inside the upload tool.

### Gaps
- Tool schemas were read from source, not from a live `tools/list`; generated JSON Schema may differ in detail.
- Strava's API reference (developers.strava.com) was not fetched to re-confirm `POST /uploads` parameters; the endpoint paths above are taken from the servers' code.

## How is the file supplied (path, URL, inline, base64, resource)? Limits, formats, polling

### Takeaway
Two conventions exist and they split by deployment: remote servers take base64 content in the tool argument; local stdio servers take a filesystem path. No server read accepts a URL to fetch or an MCP resource URI, and none polls on the caller's behalf.

### Cited Findings
- Base64 in argument: justmytwospence `file_content` (remote streamable HTTP server; explicit 25 MiB decoded cap, canonical-base64 check) — [src/tools/uploads.ts](https://github.com/justmytwospence/strava-mcp/blob/main/src/tools/uploads.ts)
- Base64 in argument: kw510 `file` (remote Cloudflare Workers server; no size check, `data_type` not validated, uploaded Blob has no filename) — [src/index.ts](https://github.com/kw510/strava-mcp/blob/main/src/index.ts)
- Local path: Stealinglight `file` (data type inferred from `.fit/.tcx/.gpx[.gz]`; a comment notes the data_type check as "security: prevents arbitrary file reads"; whole file buffered, no size cap in the handler) — [internal/tools/uploads.go](https://github.com/Stealinglight/StravaMCP/blob/main/internal/tools/uploads.go)
- Local path: Guutong `file_path` (absolute path; `fs.readFile`; no size cap) — [src/tools.ts](https://github.com/Guutong/strava-mcp-kit/blob/main/src/tools.ts)
- Formats: all four accept fit, tcx, gpx and gzip variants (kw510 by passing any string through) — same four sources as above
- Polling: each exposes a separate status tool; justmytwospence's description says "Poll sparingly" and its upload handler only enqueues a later activity-list sync — [src/tools/uploads.ts](https://github.com/justmytwospence/strava-mcp/blob/main/src/tools/uploads.ts)
- Third-party hosted connectors show the same base64 pattern at search-snippet level: Merge's Strava connector has `upload_activity` taking base64 content plus data type and a `get_upload` tool — [Merge](https://www.merge.dev/connectors/strava) (not opened; snippet only)

### Inferences
- With only four low-adoption implementations, "dominant convention" is weak evidence: 2 base64, 2 local path. The split is explained by whether the server shares a filesystem with the client.
- Base64-in-argument makes the model emit the whole file as tokens; a 25 MiB cap is far above what a model can realistically produce, so the practical limit is the client's output budget, not the server's check. Only small GPX/TCX files are plausible through that route.

### Gaps
- No evidence found of any server using MCP resources, resource links, or a server-fetched URL for upload input.
- No measurements of real-world upload sizes that succeed through base64 arguments.

## Servers without file upload: manual activity instead? Open requests for upload?

### Takeaway
r-huijts offers neither upload nor manual activity creation; a community PR adding both was closed unmerged on 2026-12-05, with the maintainer noting `activity:write` is not requested. A smaller `update-activity` PR that would add `activity:write` is still open.

### Cited Findings
- r-huijts PR #57 ("feat: add extensive strava tools suite…", opened 2026-07-13) added `create-activity`, `update-activity`, `upload-activity`, `get-upload-status` among others; closed unmerged 2026-12-05. Maintainer: "Unfortunately it's too large to review and merge safely as one PR, so I'm closing it." and "`create-activity`, `upload-activity` and `update-activity` need the `activity:write` scope, which isn't requested." and "Small, focused PRs are very welcome" — [PR #57](https://github.com/r-huijts/strava-mcp/pull/57)
- r-huijts PR #38 ("feat: add activity update tool", opened 2026-03-25, still open) adds `update-activity` via `PUT /activities/{id}` and adds `activity:write` to required scopes; maintainer comment 2026-12-05: "adding `activity:write` means existing users must reconnect (`connect-strava` with `force: true`) before this tool works." — [PR #38](https://github.com/r-huijts/strava-mcp/pull/38)
- GitHub issue search on r-huijts for "upload" returns no issues; the only upload-related item is PR #57 — [issue search](https://github.com/r-huijts/strava-mcp/issues?q=upload)
- ljcl/strava-mcp has `create-activity` (manual entry: "Creates a manual activity (no device recording)… Requires the activity:write scope") and `update-activity`, but no `/uploads` call — [apps/server/src/stravaClient.ts](https://github.com/ljcl/strava-mcp/blob/main/apps/server/src/stravaClient.ts); [tools dir](https://github.com/ljcl/strava-mcp/tree/main/apps/server/src/tools)
- gabeperez, eddmann, MariyaFilippova, tomekkorbak: no activity write tools; eddmann's only write is `star_segment` — [eddmann segments.py](https://github.com/eddmann/strava-mcp/blob/main/src/strava_mcp/tools/segments.py); [gabeperez mcp-server.ts](https://github.com/gabeperez/strava-mcp/blob/main/src/mcp-server.ts)

### Inferences
- For r-huijts, the blocker to upload is scope migration (forcing every existing user to re-authorise) and review size, not a stated objection to uploads; a small focused upload PR appears welcome but none exists.

### Gaps
- PR/issue coverage relies on GitHub search keyword matches; an upload request phrased differently could be missed.
- Issues on the low-star repos were not checked.

## Multi-platform fitness MCP servers covering Strava with upload

### Takeaway
I found no multi-platform fitness MCP server that both meets the bar and uploads files to Strava. The one high-adoption platform with a Strava provider and an MCP server (open-wearables, 2,862 stars) exposes read-only MCP tools.

### Cited Findings
- the-momentum/open-wearables: 2,862 stars, Python, MIT, pushed 2026-12-07; has a Strava provider (OAuth, webhooks, workout import) and an `mcp/` package whose tools are `get_users`, `get_timeseries`, `get_activity_summary`, `get_menstrual_cycles`, `get_workout_events`, `get_sleep_summary` — all reads against its own API — [repo](https://github.com/the-momentum/open-wearables); [mcp/app/tools](https://github.com/the-momentum/open-wearables/tree/main/mcp/app/tools)
- thetahealth/mirobody: 1,951 stars, Apache-2.0, pushed 2026-12-07; a grep of the repo for "strava" returns no files — [repo](https://github.com/thetahealth/mirobody)
- Adjacent single-platform servers that clear the bar (not Strava): Taxuspt/garmin_mcp 1,606 stars (MIT, pushed 2026-10-24) with `upload_course` / `upload_workout` / `upload_workouts` tools but no activity-file upload tool in `src/`; mvilanova/intervals-mcp-server 400 stars (GPL-3.0, pushed 2026-08-02); hhopke/intervals-icu-mcp 126 stars (marked retired) — [garmin_mcp tool_annotations.py](https://github.com/Taxuspt/garmin_mcp/blob/main/src/garmin_mcp/tool_annotations.py); [GitHub search](https://github.com/search?q=garmin+mcp+stars%3A%3E%3D50&type=repositories)

### Inferences
- Athletes wanting file-based writes from an LLM more often target Garmin Connect or Intervals.icu, which then sync to Strava; the Strava-side upload path is thinly served.

### Gaps
- Async-IO/pierre_mcp_server (a known multi-provider fitness MCP) could not be cloned (authentication prompt; possibly private or renamed), so its Strava write support is unknown.
- CodeWithCJ/SparkyFitness (6,986 stars) and dreeveapp/dreeve (2,238 stars) matched a broad search but were not inspected for MCP or Strava upload.
- Intervals.icu MCP servers were not checked for an activity-file upload tool.

## Overall: dominant upload input convention, and how many are read-only?

### Takeaway
Among servers that meet the bar, the count with file upload is zero: the single established server (r-huijts) and Strava's own connector do not upload. Across all 11 Strava servers whose code was read, 4 upload (2 base64 argument, 2 local path), 1 more creates manual activities only, and 6 have no activity write.

### Cited Findings
- Code-verified tally (2026-12-07):

| Server | Stars | Last commit | Transport | `activity:write` | File upload | Input | Manual activity |
|---|---|---|---|---|---|---|---|
| r-huijts/strava-mcp | 511 | 2026-12-07 | stdio | no | no | n/a | no |
| kw510/strava-mcp | 26 | 2025-04-14 | remote SSE (CF Workers) | yes | `createUpload` | base64 string | `createActivity` |
| tomekkorbak/strava-mcp-server | 25 | 2025-06-05 | stdio | no | no | n/a | no |
| MariyaFilippova/mcp-strava | 22 | 2026-07-24 | stdio | no | no | n/a | no |
| gabeperez/strava-mcp | 19 | 2026-04-05 (clone HEAD) | remote (CF Workers) | no | no | n/a | no |
| eddmann/strava-mcp | 9 | 2026-05-20 | stdio + HTTP | no | no | n/a | no |
| Guutong/strava-mcp-kit | 1 | 2026-05-07 | stdio | yes | `strava_create_upload` | absolute local path | not checked |
| justmytwospence/strava-mcp | 0 | 2026-11-28 | streamable HTTP (self-hosted) | yes | `strava_create_upload` | base64 string, 25 MiB cap | `strava_create_activity` |
| Stealinglight/StravaMCP | 0 | 2026-04-05 (clone HEAD) | not confirmed | yes | `strava_create_upload` | local path | not checked |
| ljcl/strava-mcp | 0 | 2026-11-29 | streamable HTTP (self-hosted) | yes | no | n/a | `create-activity` |
| Strava official connector | n/a | n/a | hosted streamable HTTP | n/a | no | n/a | no |

  Sources: the per-server code links in the sections above; star counts from [GitHub search](https://github.com/search?q=strava+mcp+in%3Aname%2Cdescription&type=repositories&s=stars&o=desc)
- gabeperez: GitHub reports pushed_at 2026-12-04 but the default-branch HEAD in the clone is dated 2026-04-05, so the December push was to another ref — [repo](https://github.com/gabeperez/strava-mcp)

### Inferences
- There is no adoption-backed convention to follow. If a convention must be named, it is "base64 content plus `data_type` enum plus Strava's optional fields (`name`, `description`, `trainer`, `commute`, `external_id`), with a separate status tool" for remote servers, and "local path" for stdio servers.
- The scope question (`activity:write` forcing re-authorisation) is the recurring practical obstacle, visible in r-huijts's PR comments.

### Gaps
- The long tail was sampled, not exhausted: roughly 40 Strava MCP repos appeared in search and 11 were read. Other 0-to-5-star repos may implement upload differently (for example URL fetch).
- Download-based adoption (npm/PyPI) could not be measured, so a low-star server with high installs would be missed; justmytwospence (npm, Docker image) is the most likely candidate and is unmeasured.
