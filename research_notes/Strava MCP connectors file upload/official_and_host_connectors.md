# Official and host-listed Strava MCP connectors (state as of 2026-12-07)

**Verification caveat for the whole file.** Research was done on 2026-12-07. Direct page fetches of `support.strava.com`, `www.strava.com`, `developers.strava.com`, `www.tredict.com` and `appsforstrava.com` all failed (hosts not resolvable from the research sandbox). Every finding attributed to those pages below was therefore read through **web-search result extracts**, not the full page, and exact wording should be re-checked against the page before being quoted. Two things were observed first-hand: (a) the official MCP registry API response for `search=strava`, and (b) a live query of the Claude connector directory. These are marked **[direct]**. Everything else is marked **[search extract]** (primary page, seen only via search) or **[secondary]** (third-party page).

## 1. Does Strava have an official MCP server or official AI connector?

### Takeaway
Yes. Strava launched a first-party, hosted, remote "Strava MCP Connector" on 2026-06-01 at `https://mcp.strava.com/mcp`, for Strava subscribers only, with Claude as launch client and Google Gemini added on 2026-10-28. Strava states it is read-only: the assistant "can't upload, edit, or delete anything".

### Cited Findings
- [search extract] Strava's help centre article describes the MCP connector as launched on 2026-06-01 as part of the Strava subscription; "only Strava subscribers have access to the MCP" — [Strava Support: Strava MCP Connector](https://support.strava.com/en-us/articles/15401531-strava-mcp-connector) (same article also appears under the slugs `how-do-i-connect-strava-to-an-ai-assistant` and `what-is-the-strava-mcp-connector`, and under the older ID [46190267796237](https://support.strava.com/hc/en-us/articles/46190267796237-Strava-MCP-Connector))
- [search extract] Endpoint and Claude Code setup command given on Strava's help page: `claude mcp add --transport http strava-mcp https://mcp.strava.com/mcp` — [Strava Support](https://support.strava.com/en-us/articles/15401531-how-do-i-connect-strava-to-an-ai-assistant)
- [secondary] Transport is Streamable HTTP (remote); auth is OAuth sign-in in a browser window opened by the MCP client — [mcpservers.org: Strava Official Remote MCP Server](https://mcpservers.org/remote-mcp-servers/strava)
- [search extract] Read-only statement, as quoted in search results from Strava's help centre: "No. The connection is read-only. Your AI assistant can read your Strava data to answer your questions, but it can't upload, edit, or delete anything." — [Strava Support](https://support.strava.com/en-us/articles/15401531-strava-mcp-connector)
- [search extract] Access is described as read-only, scoped to the user's own account, and revocable at any time from Strava settings — [Strava Support](https://support.strava.com/en-us/articles/15401531-strava-mcp-connector); repeated by [Marathon Handbook](https://marathonhandbook.com/strava-now-lets-runners-talk-to-their-training-data-through-claude/)
- [search extract] Supported clients per Strava's help centre: Claude "since June 2026" and Google Gemini "since October 2026"; setup instructions cover Claude web/desktop (Claude.ai, Claude Cowork), Claude Code and Gemini — [Strava Support](https://support.strava.com/en-us/articles/15401531-how-do-i-connect-strava-to-an-ai-assistant)
- [secondary] Launch was announced on 2026-06-01; rollout was gradual, and subscribers could check eligibility on the MCP settings page — [T3](https://www.t3.com/active/strava-claude-ai-training-data-integration-0626), [Marathon Handbook](https://marathonhandbook.com/strava-now-lets-runners-talk-to-their-training-data-through-claude/), [iPhone in Canada, 2026-06-01](https://www.iphoneincanada.ca/2026/06/01/sync-your-strava-workouts-with-claude/)
- [secondary] Data reachable per press coverage: full activity history, per-second heart rate and pace, GPS routes, cycling power, club and event information — [T3](https://www.t3.com/active/strava-claude-ai-training-data-integration-0626)
- [secondary] Gemini integration announced 2026-10-28, US-first rollout, available to Strava subscribers regardless of Gemini plan, described as optional and read-only (Gemini can read but not edit activity history) — [9to5Mac, 2026-10-29](https://9to5mac.com/2026/10/29/strava-adds-google-gemini-integration-with-personalized-workout-insights/), [the5krunner, 2026-10-30](https://the5krunner.com/2026/10/30/quick-read-strava-training-data-now-works-inside-gemini/)
- [secondary] A training-platform vendor's summary of the launch is titled "Strava launches an MCP server. Read yes, write no." — [Tredict blog](https://www.tredict.com/blog/strava_mcp_server/) (competitor; page not readable from here)
- [secondary] Strava warns that figures the assistant reports may not always match what the Strava app shows — [Marathon Handbook](https://marathonhandbook.com/strava-now-lets-runners-talk-to-their-training-data-through-claude/)
- **Tool list [direct].** The Claude connector directory entry named "Strava" (description: "Analyze, summarize, and explore your Strava data") lists exactly eight tools: `health`, `get_athlete_profile`, `list_activities`, `get_athlete_zones`, `get_activity_streams`, `get_activity_performance`, `get_club_info`, `get_gear`. Queried 2026-12-07 through the Claude connector-directory search available in the research session (no public URL for the query; the directory itself is at [claude.ai/directory](https://claude.ai/directory)). None of the eight is a write or upload tool.
- [secondary] Tool-count conflict: one guide describes "nine MCP tools" for the official server — [Trail Runner Substack](https://trailrunner.substack.com/p/how-to-use-the-strava-mcp-the-new); the directory query above returned eight.

### Inferences
- The official connector has no upload path of any kind: Strava says so in words, and the eight tool names seen in the Claude directory are all getters plus a health check.
- The eight-vs-nine discrepancy is probably a tool added or removed between the Substack article and December 2026, or a count that includes/excludes `health`. It does not change the read-only conclusion.
- The directory entry is presumably the Strava-published one (name, description and tool set match the official product), but the directory query result does not show a publisher field, so publisher attribution is not confirmed first-hand.

### Gaps
- Per-tool parameters and descriptions of the official server were not obtained (would need a `tools/list` against `mcp.strava.com` with a subscriber account).
- OAuth details (scopes requested, dynamic client registration vs pre-registered clients) were not found in any source read.
- No Strava press release or Anthropic-side announcement was located; launch facts rest on the help centre and trade press.
- Whether the connector is still limited to specific countries for Claude was not established (only the Gemini US-first limit was reported).

## 2. Is there a Strava connector in Claude's directory, the official MCP registry, or ChatGPT's app directory?

### Takeaway
Claude's connector directory lists a "Strava" connector (read-only, eight tools). The official MCP registry contains no Strava-published entry, only community/third-party ones. ChatGPT has no Strava-published app; its directory carries a third-party "Analyze Strava data" app, and Strava's help centre does not list ChatGPT as a supported client.

### Cited Findings
- **Claude directory [direct].** Entry "Strava", directory UUID `135cc9eb-d5aa-4e24-81b0-6e78a3cff862`, requires auth (not authless), tools as listed in section 1. Observed 2026-12-07 — [claude.ai/directory](https://claude.ai/directory)
- **Claude directory [direct].** The same search also returned a third-party multi-source fitness connector, "athletedata" ("Connect Garmin, WHOOP, Oura, Apple Health and 40+ apps so Claude can analyse your training, sleep and HRV and send workouts straight to your watch", 180 tools). Its visible tool names are Apple Health/calendar/analysis tools; no Strava upload tool was visible in the truncated list. Observed 2026-12-07 — [claude.ai/directory](https://claude.ai/directory)
- **Official MCP registry [direct].** `GET /v0/servers?search=strava` on 2026-12-07 returned 27 version entries across 7 server names, all `status: active`, none in a Strava-owned namespace — [registry.modelcontextprotocol.io](https://registry.modelcontextprotocol.io/v0/servers?search=strava):
  - `ai.com.mcp/strava` — "HAPI Strava MCP Server", remote streamable-http `https://strava.run.mcp.com.ai/mcp`; latest 3.0.0+0.7.1 (2026-02-19), beta 2026-09-14
  - `dev.cotlet/strava` — "Strava MCP Server and API by Cotlet", remote streamable-http `https://cotlet.dev/mcp/v1/strava`; latest 1.0.2 (2026-11-10); description "list activities, update activity gear, read club leaderboard"
  - `io.github.ArjanLig/strava-mcp` — PyPI `strava-training-mcp`, stdio; 0.3.2 (2026-03-26)
  - `io.github.davidmosiah/strava-mcp` — npm `strava-mcp-unofficial`, stdio; 0.4.6 (2026-05-29)
  - `io.github.ljcl/strava-mcp` — OCI `ghcr.io/ljcl/strava-mcp`, self-hosted streamable-http on `localhost:3000`; 3.0.0 (2026-08-23)
  - `io.github.millerchou/strava-mcp-bridge` — npm `strava-mcp-bridge`, stdio; 0.1.1 (2026-07-11); "Use Strava's official MCP from Codex and other local stdio clients without a developer app"
  - `ai.softskillsacademy/destrava` — unrelated name collision (not Strava)
- [secondary] ChatGPT directory listing "Analyze Strava data" is published by a developer called Performance Signal, not Strava — [chatgpt.com app listing](https://chatgpt.com/plugins/plugin_asdk_app_6a4eda49a1c08191b662a0adb444785a) (seen via search extract)
- [secondary] As of 2026-11-24, Strava's help centre did not list ChatGPT as a supported assistant — [dev.to guide](https://dev.to/pedroaraujo/how-to-connect-garmin-and-strava-to-claude-or-chatgpt-585b)
- [secondary] Third parties (Windsor.ai, stats.training) sell their own Strava-to-ChatGPT links via personal MCP URLs — [Windsor.ai](https://windsor.ai/connect/strava-to-chatgpt-integration/), [stats.training](https://stats.training/blog/strava-official-mcp-what-about-garmin)

### Inferences
- The `strava-mcp-bridge` registry entry is a wrapper around Strava's own server, so it inherits the read-only surface.
- Registry descriptions of the third-party entries mention at most metadata writes ("update activity gear"); none advertises file upload in its registry description. Tool-level detail for these belongs to the community-server researcher.
- Listing in the open MCP registry is self-service and is not an endorsement by Strava or by a host; only the Claude directory entry counts as host-listed.

### Gaps
- The Claude directory search covers "only a part of the connector directory" per its own note, so other Strava-related entries may exist.
- The ChatGPT app directory was not browsed directly; absence of a Strava-published app rests on search results and one third-party guide.
- Gemini's own extension/connector listing page for Strava was not inspected.
- `github.com/modelcontextprotocol/servers` was not checked for a Strava entry.

## 3. If an official/host-listed connector supports uploads, how does the upload tool take its input?

### Takeaway
Not applicable: no official or host-listed Strava connector found exposes an upload tool, so there is no input mechanism (URL, base64, path, resource or attachment) to describe.

### Cited Findings
- [search extract] Strava: the assistant "can't upload, edit, or delete anything" — [Strava Support](https://support.strava.com/en-us/articles/15401531-strava-mcp-connector)
- [direct] The Claude directory "Strava" entry's eight tools contain no create/upload/update tool (2026-12-07) — [claude.ai/directory](https://claude.ai/directory)
- [search extract] For reference, the only documented programmatic upload path is the REST API: `POST https://www.strava.com/api/v3/uploads` as `multipart/form-data`, with required `data_type` (`fit`, `fit.gz`, `tcx`, `tcx.gz`, `gpx`, `gpx.gz`, case-insensitive) and optional `external_id` (defaults to filename); returns 201 on acceptance, 400 on error — [Strava Developers: Uploading to Strava](https://developers.strava.com/docs/uploads/)

### Inferences
- Any MCP tool that uploads to Strava must itself hold the file bytes and POST them as multipart to Strava's API; how it obtains those bytes from the model/host is a design choice of the third-party server, not something Strava or a host has standardised for Strava.

### Gaps
- Whether Gemini's Strava integration differs in surface from the MCP tool set was not verified (coverage says read-only).

## 4. What do Strava's API Agreement/Policy and developer docs say about AI use, uploads, rate limits and the single-athlete limit?

### Takeaway
Strava's API Policy effective 2026-06-01 reportedly bars using Strava API data with any "AI Application" (§5.3) and bars operating any MCP server or comparable agent interface over Strava API data (§5/§5.16), with Strava's own MCP as the sole carve-out for personal subscriber use (§3.5). The upload endpoint (`POST /uploads`, `activity:write`) still exists; no source read states whether uploading via a third-party AI/MCP tool is specifically allowed or forbidden. New API apps start in "Single Player" mode with capacity for one athlete.

### Cited Findings
**AI / MCP clauses (official page seen only as search fragments; clause numbers come largely from secondary sources)**
- [search extract] Section 5 bars a developer from operating an MCP server or similar agent-mediated interface exposing Strava API materials or data, and says the restrictions "apply to any successor or analogous protocol or technology that performs a function comparable to an MCP Server, regardless of name" — [Strava API Policy (2026)](https://www.strava.com/legal/api_policy)
- [search extract] Section 3.5: Strava's own MCP is the authorised first-party agent interface; subscribers may use it for personal use of their own data and may bring their own AI application to it; not for commercial or third-party access — [Strava API Policy (2026)](https://www.strava.com/legal/api_policy)
- [secondary] §5.3 wording as quoted by third parties: no use of Strava data "in connection with the development, training, evaluation, or operation of any AI Application", with listed activities including retrieval-augmented generation and "ingestion into a context window or working memory" — [Sahha](https://sahha.ai/blog/health-api-ai-restrictions/), [Vorp Labs](https://vorplabs.com/agent-tools/strava-mcp)
- [secondary] §5.16 names "no-code-AI platform", "aggregator" and "any MCP Server" among barred pass-through/re-exposure arrangements; policy effective 2026-06-01 — [GitHub issue quoting the policy](https://github.com/Wombat164/vitai/issues/29), [GitHub issue](https://github.com/mkuzmik/train-with-gpt/issues/34)
- [secondary] Vendor claim that the policy bars API-built apps from using Strava data with any AI application, the official connector being the only named exception — [Windsor.ai](https://windsor.ai/connect/strava-to-chatgpt-integration/) (vendor sells a competing integration)
- [secondary] Interpretation conflict: some commentary reads the ban as covering only MCP servers a developer operates; others read it as covering any MCP server exposing Strava data — [Vorp Labs](https://vorplabs.com/agent-tools/strava-mcp) vs [Sahha](https://sahha.ai/blog/health-api-ai-restrictions/)

**Developer programme / athlete capacity**
- [secondary] A new app starts in Single Player mode with capacity of 1 athlete (the developer) — [aifitnessapi.com](https://aifitnessapi.com/integrate/strava-api)
- [search extract] Standard Tier developers can self-upgrade "(up to 10 athletes, higher rate limits) directly from your API settings dashboard – no formal review required"; more than 10 athletes needs review — [Strava Community Hub: An Update To Our Developer Program](https://communityhub.strava.com/insider-journal-9/an-update-to-our-developer-program-13428)
- [secondary] A Strava subscription is required for API access: new Standard Tier developers from 2026-06-01, existing ones from 2026-06-30 (US price cited: $11.99/month or $79.99/year); Extended Access developers unaffected — [appsforstrava.com](https://appsforstrava.com/blog/strava-developer-program-changes-2026), [Sahha](https://sahha.ai/blog/strava-api-changes-2026/), [Gigazine, 2026-06-02](https://gigazine.net/gsc_news/en/20260602-strava-ai-scraping/)
- [secondary] Apps routing Strava data through third-party intermediary platforms are no longer supported — [Strava Community Hub](https://communityhub.strava.com/insider-journal-9/an-update-to-our-developer-program-13428)
- [secondary] On 2026-09-01 Strava removed Club Activities, Club Members and Club Admins endpoints and restricted Explore Segments to Extended Access apps — [appsforstrava.com](https://appsforstrava.com/blog/strava-developer-program-changes-2026)
- [secondary] Base URL: a new `https://api-v3.strava.com` is reported as available from 2027-01-04 with `https://www.strava.com/api/v3` continuing to work; another source dates the change 2026-09-01 (sources conflict) — [appsforstrava.com](https://appsforstrava.com/developers/getting-started); contradicted by [Sahha](https://sahha.ai/blog/strava-api-changes-2026/)
- [search extract] Requests to raise rate limits or athlete capacity are handled at Strava's discretion and are not guaranteed — [Strava API Policy](https://www.strava.com/legal/api_policy)

**Uploads**
- [search extract] `POST /uploads` requires the `activity:write` scope requested at authorisation — [Strava Developers: Uploading](https://developers.strava.com/docs/uploads/)
- [search extract] Supported file types are FIT, TCX and GPX (plus gzipped variants); "new file types are not on the road map" — [Strava Developers: Uploading](https://developers.strava.com/docs/uploads/)
- [search extract] Upload is asynchronous: the activity does not appear in other API requests until processing succeeds; poll upload status at an interval of one second or longer — [Strava Developers: Uploading](https://developers.strava.com/docs/uploads/)
- [search extract] TCX sport detection maps only 'biking', 'running', 'hiking', 'walking', 'swimming'; appending "with barometer" to the creator name makes Strava use the file's elevation data (TCX/GPX) — [Strava Developers: Uploading](https://developers.strava.com/docs/uploads/)
- [search extract] Consumer web uploader limit: files must be 25 MB or smaller (not confirmed for the API) — [Strava Support: How to get your Activities to Strava](https://support.strava.com/en-us/articles/15402066-how-to-get-your-activities-to-strava)

**Rate limits**
- [search extract] Limits are per application, on 15-minute and daily windows; the "read" limit covers all endpoints except POST uploads, so uploads count only against the overall limit — [Strava Developers: Rate Limits](https://developers.strava.com/docs/rate-limits/)
- [search extract] Figures conflict: search output attributed "400 requests / 15 min & 4,000 / day" to Strava's docs for apps with expanded access, while a community reply cites an older default of 100 / 1,000 — [Strava Developers: Rate Limits](https://developers.strava.com/docs/rate-limits/); [Strava Community Hub thread](https://communityhub.strava.com/developers-api-7/rate-limit-questions-12328)
- [search extract] Responses carry rate-limit and usage headers — [Strava Community Hub thread](https://communityhub.strava.com/developers-api-7/unintentionally-exceeded-api-rate-limit-12606)

### Inferences
- The AI clauses are framed around Strava data flowing *out* of the API into an AI system. A pure write path (the user's own file, originating outside Strava, pushed in through `POST /uploads`) is not obviously the conduct §5.3 targets. But a tool that does so through an MCP server registered as a Strava API application would still be "an MCP server" using "Strava API materials", which the reported §5/§5.16 text appears to bar regardless of direction. This is an interpretation, not something any source states; it needs a reading of the full policy text.
- A personal uploader used only by its developer fits within Single Player capacity (1 athlete) without review, but the developer now needs a paid Strava subscription to hold API access.
- Upload volume for one athlete is nowhere near any of the reported rate-limit figures.

### Gaps
- **The full verbatim text of the API Policy / API Agreement could not be read** (`www.strava.com` unreachable). Clause numbers and quotes for §3.5, §5.3, §5.16 are from search fragments and third-party quotation; the definition of "AI Application" and of "MCP Server" was not seen.
- No source read addresses whether an AI assistant *writing* to Strava (uploads, `activity:write`) via a third-party tool is permitted. Nothing found confirms or denies it.
- Current default rate-limit numbers for a Single Player app and for the self-upgraded 10-athlete level were not established; the commonly cited historical default (200 per 15 min / 2,000 per day overall; 100 / 1,000 read) was not confirmed by any source in this session.
- Strava brand guidelines were not reviewed.
- The API-side file size limit for uploads was not found.
- Whether manual (file-less) activity creation via `POST /activities` is still available in 2026 was not verified; one search extract, apparently from the legacy `strava.github.io` docs, said file-less creation is unsupported, which conflicts with the long-standing existence of that endpoint.

## 5. Any stated plans or announcements from Strava about MCP / AI agent access?

### Takeaway
Strava has only said it intends to support more AI assistants over time; it delivered Gemini in October 2026. No announcement of write/upload capability for the MCP connector was found.

### Cited Findings
- [search extract] At launch Strava said it was launching with Anthropic (Claude) and "looking to support other AI clients in the future"; the current help text says "we're looking at adding more AI assistants in the future" — [Strava Support](https://support.strava.com/en-us/articles/15401531-strava-mcp-connector)
- [secondary] Gemini support announced 2026-10-28, US-first, no dates given for other countries — [9to5Mac](https://9to5mac.com/2026/10/29/strava-adds-google-gemini-integration-with-personalized-workout-insights/), [GSMArena](https://www.gsmarena.com/strava_google_gemini_integration-news-75280.php)
- [secondary] The developer-programme changes (paid API access, AI restrictions) were framed in press coverage as a response to AI-driven data scraping — [Gigazine, 2026-06-02](https://gigazine.net/gsc_news/en/20260602-strava-ai-scraping/)

### Inferences
- Strava's direction is to channel all AI access through its own read-only connector while closing third-party AI/MCP use of the API; that makes an official upload tool unlikely in the near term, though nothing rules it out.

### Gaps
- No roadmap statement about write tools, ChatGPT support, or non-subscriber access was found. Absence of evidence only: Strava's blog/press pages could not be fetched.
