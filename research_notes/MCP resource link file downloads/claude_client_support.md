# Claude client support for MCP `resource_link` and file-returning tool results (state as of 2026-12-07)

Conventions used below:
- **[DOC]** = official Anthropic documentation, fetched 2026-12-07 (pages carry no publication date unless noted).
- **[ISSUE]** = a user-filed GitHub issue (community evidence, not confirmed by Anthropic). Issue metadata and bodies were read through the GitHub search API on 2026-12-07; **issue comments could not be read** (repo API access is restricted in this session), so I do not know what Anthropic staff replied in any of them.
- **[SPEC]** = MCP specification text read from a clone of `github.com/modelcontextprotocol/modelcontextprotocol` (HEAD `1df64b2`, 2026-12-06).
- "Custom connector" = a remote MCP server the user adds to Claude by URL (the polar-flow-mcp case).

## 1. Per surface: what happens to a `resource_link` returned by a tool?

### Takeaway
No official Anthropic document says any Claude surface dereferences, displays, or offers a download for a `resource_link` in a tool result; the "what the server exposes" list for connectors names only text and image tool results. The only evidence is community bug reports: the link is "silently ignored" on Claude Code and claude.ai (closed "not planned"), in Claude Code the model can sometimes follow it with the resource-read tool (at the cost of context), and on claude.ai a `resource_link` block has even broken delivery of the result to an MCP App widget.

### Cited Findings
- [DOC] Anthropic's list of what a connector server can expose to Claude is: "Tools, prompts, and resources", "Text and image-based tool results", "Text and binary resources". `resource_link` and embedded-resource tool results are not on the list. The same page says "Claude implements a subset of the MCP specification" and that Claude "doesn't yet support" resource subscriptions, sampling, and "Advanced or draft capabilities, apart from file transfers, which are in beta". — [Build an MCP server for Claude](https://claude.com/docs/connectors/building/index.md)
- [DOC] The same connector infrastructure backs all surfaces: "Claude connects to your server from claude.ai, Claude Desktop, Claude mobile, Cowork, and Claude Code, and the same connector infrastructure backs all of them." — [Build an MCP server for Claude](https://claude.com/docs/connectors/building/index.md)
- [DOC] The only official sentence found that mentions `resource_link` at all is about MCP Apps downloads, and it is negative: "omit `resource_link` items, because Claude doesn't fetch them for the view. If you send only `resource_link` items, Claude refuses the request." — [Download files from your MCP App](https://claude.com/docs/connectors/building/mcp-apps/download-files.md)
- [SPEC] The protocol itself does not oblige a client to fetch a link: "the tool will return a URI that can be subscribed to or fetched by the client"; "Resource links returned by tools are not guaranteed to appear in the results of a `resources/list` request." — [MCP spec 2026-07-28, server/tools](https://github.com/modelcontextprotocol/modelcontextprotocol/blob/main/docs/specification/2026-07-28/server/tools.mdx)
- [ISSUE] Claude Code + claude.ai, filed 2026-04-26, closed "not planned" (stale) 2026-05-29: "Claude Code and Claude.ai do not fetch or render `resource_link` items returned from MCP tool results… The tool call is treated as successful but the resource is completely dropped." The reporter also notes "There is also no documentation stating which MCP resource/content types are actually supported." — [anthropics/claude-code#53453](https://github.com/anthropics/claude-code/issues/53453)
- [ISSUE] Claude Code, filed 2025-07-01, closed "completed" 2025-07-07: a tool returning only a `resource_link` (an `https://` docs URL) led Claude to say the tool "ran successfully but returned no output". The closing reason is recorded as completed, but I could not read the comments to see what changed. — [anthropics/claude-code#2826](https://github.com/anthropics/claude-code/issues/2826)
- [ISSUE] Claude Code 1.0.84, filed 2025-08-19, closed "not planned" 2026-01-08: here the `resource_link` JSON **was** visible to the model, which then called `readMcpResource` on the URI itself; reading a ~100 KB image this way filled the context window. So in Claude Code the link reaches the model as text and the model may choose to read it; the harness does not auto-fetch it. — [anthropics/claude-code#6099](https://github.com/anthropics/claude-code/issues/6099)
- [ISSUE] Claude Code 2.1.185 (desktop app session), filed 2026-07-06, closed "not planned" (stale) 2026-08-31: Figma's `get_design_context` returns `resource_link` blocks "which can never be dereferenced" because `ReadMcpResourceTool` answered "Server … does not support resources" even though the server declared the capability. The issue lists earlier related reports (#2826, #4110, #38460, #53453) as "closed without a fix". — [anthropics/claude-code#74712](https://github.com/anthropics/claude-code/issues/74712)
- [ISSUE] claude.ai web, custom connector, observed 2026-08-02, closed as duplicate 2026-10-12: when a tool result contained a `resource_link` block, claude.ai delivered "no tool-result event at all" to the tool's MCP App widget; removing the block fixed it. "The model-facing text path is unaffected." — [anthropics/claude-ai-mcp#753](https://github.com/anthropics/claude-ai-mcp/issues/753)
- [ISSUE] The hosted connector's result validator does know the type: a 2026-09 validation error dump lists `"resource_link"` among the accepted `content[].type` values (text, image, audio, resource_link, resource). So a `resource_link` is schema-valid on the hosted path; it just is not acted on. — [anthropics/claude-code#94746](https://github.com/anthropics/claude-code/issues/94746)

Per-surface summary (documented vs reported):

| Surface | Calls `resources/read` on a tool's `resource_link`? | Shown / downloadable to user? | Evidence |
|---|---|---|---|
| claude.ai web | Not documented; reported as not fetched | Reported as dropped, no UI | #53453, #753 (community) |
| Claude mobile (iOS/Android) | No information found | No information found | none |
| Claude Desktop, remote connector | Not documented; same hosted connector path as web | No UI reported | inference from "same connector infrastructure" doc + #94746 |
| Claude Desktop, local stdio / desktop extension | No information found | No information found | none |
| Claude Code (CLI/IDE) | Not automatic; the model can call the resource-read tool on the URI (only resolves if the server serves that URI via `resources/read`) | No download UI; link is JSON in the transcript | #6099, #74712 (community); resource tools documented |
| Claude Code web/cloud sessions | No specific information | No specific information | none |
| Cowork | No specific information | No specific information | none |
| Claude API MCP connector | No: "only tool calls are currently supported" | n/a (developer's app) | official doc, see section 7 |

### Inferences
- For a custom connector, a `resource_link` is at best inert model-visible metadata and at worst harmful (it broke MCP App widget delivery on claude.ai in #753, a duplicate whose original I did not identify). It is not a mechanism that puts a file in the user's hands on any Claude surface as of December 2026.
- An `https://` URI inside a `resource_link` is not something the client fetches; `resources/read` goes to the MCP server, so only URIs the server itself serves are readable, and only where the model has a read-resource tool (Claude Code).
- Because polar-flow-mcp already ships MCP App UIs, #753 is directly relevant: adding a `resource_link` block to a result that drives a widget could stop the widget from receiving data on claude.ai (reported August 2026; current state unverified).

### Gaps
- No official support matrix for tool-result content types exists (the absence is itself the complaint of #53453). Behaviour on mobile, Cowork, Claude Code cloud sessions and Desktop-with-local-servers for `resource_link` is undocumented and I found no reports.
- I could not read issue comment threads, so any Anthropic statement inside #2826 (why it was closed "completed" in July 2025) or #53453 is unknown.
- I did not run a live test against any Claude surface.

## 2. Do the surfaces support MCP resources at all, and can a user save a resource as a file?

### Takeaway
Resources are officially supported for connectors (text and binary) and Claude Code documents `@server:uri` mentions plus list/read tools, but no document describes a "save this resource as a file" action on any surface. Community reports say Claude Desktop chat lists resources but never offers them, while claude.ai does.

### Cited Findings
- [DOC] Connector servers can expose "Tools, prompts, and resources" and "Text and binary resources"; resource subscriptions are not supported. — [Build an MCP server for Claude](https://claude.com/docs/connectors/building/index.md)
- [DOC] Claude Code: "MCP servers can expose resources that you can reference using @ mentions… With `claude -p`, a resource mention stays plain text." Format `@server:protocol://resource/path`. "Resources are automatically fetched and included as attachments when referenced"; "Claude Code automatically provides tools to list and read MCP resources when servers support them." — [Claude Code MCP docs](https://code.claude.com/docs/en/mcp)
- [DOC] Claude Code sends `resources/list` on connect: "Claude Code sends it capability discovery requests such as `tools/list`, `prompts/list`, and `resources/list`." MCP Apps `ui://` resources are hidden from `@` suggestions and the list tool, but "Reading a UI resource by its URI still works." — [Claude Code MCP docs](https://code.claude.com/docs/en/mcp)
- [ISSUE] Title only (body not read), filed 2026-11-10, open: "Claude Desktop chat: MCP resources fetched with resources/list but never offered or read; same connector works on claude.ai". — [anthropics/claude-ai-mcp#1247](https://github.com/anthropics/claude-ai-mcp/issues/1247)
- [ISSUE] Claude Desktop, filed 2026-05-14, open: embedded resources "reach the LLM … but are not surfaced visually" — "no clickable artifact, no downloadable file, no preview panel." — [anthropics/claude-ai-mcp#287](https://github.com/anthropics/claude-ai-mcp/issues/287)
- [DOC] The API-side SDK helpers `mcp_resource_to_content` / `mcp_resource_to_file` convert a resource you read yourself into a content block or an uploadable file; this is for developers running their own MCP client, not a Claude-app feature. — [MCP connector (API)](https://platform.claude.com/docs/en/agents-and-tools/mcp-connector)

### Inferences
- In every documented flow a resource is context for the model (an attachment to the prompt), not a user download. In Claude Code the user can ask Claude to write a text resource's content to a local file with its file tools; that is ordinary agent behaviour, not a client feature, and it is lossy/expensive for large or binary content.
- In Claude Code cloud sessions a file written this way lands in the cloud container, not on the user's device.

### Gaps
- No official description of the claude.ai / Desktop / mobile resource picker (how a user attaches a connector resource) was found on claude.com/docs; the claude.ai-works claim rests on an issue title.
- Whether claude.ai shows an attached binary resource as a downloadable chip is not documented.

## 3. Embedded resources (`type: "resource"`, text or blob) and tool-result size limits

### Takeaway
Embedded text resources reach the model but are not surfaced as files; embedded **binary** resources through hosted/custom connectors have repeatedly failed validation (`-32602`) or been misrouted as images during 2026, with mixed fix status. Documented result-size ceilings are about 150,000 characters on claude.ai/Desktop and 25,000 tokens (50,000 characters before spill-to-file) in Claude Code — a ~300 KB GPX file does not fit inline on the hosted surfaces.

### Cited Findings
- [DOC] Size and time limits: "Maximum tool result size: ~150,000 characters" for "claude.ai and Desktop"; "25,000 tokens, configurable with `MAX_MCP_OUTPUT_TOKENS`" for Claude Code. Tool call timeout: "240 seconds per tool call" (claude.ai and Desktop); configurable with `MCP_TOOL_TIMEOUT` in Claude Code. — [Build an MCP server for Claude](https://claude.com/docs/connectors/building/index.md)
- [DOC] Claude Code: warning at 10,000 tokens; default max 25,000 tokens; "when a successful result with no image content exceeds the token limit, Claude Code saves it to a file and replaces it in the conversation with a message that names the file path" (in the session's `tool-results` directory under `~/.claude/projects/`). Independently, a text result "longer than 50,000 characters" is saved to a file "whatever its token count". A tool can raise that with `_meta["anthropic/maxResultSizeChars"]` "up to a hard ceiling of 500,000 characters". HTTP/SSE responses over 16 MiB fail. — [Claude Code MCP docs](https://code.claude.com/docs/en/mcp)
- [DOC] Claude Code images: PNG/JPEG/GIF/WebP are shown to the model inline and "Claude Code also saves the original bytes to a file in the session's `tool-results` directory … and gives Claude the path" (requires v2.1.283+). The docs page does not describe non-image blobs. — [Claude Code MCP docs](https://code.claude.com/docs/en/mcp)
- [ISSUE] Claude Desktop 2.110.0 with a self-hosted remote server over Streamable HTTP + OAuth, filed 2026-09-16, **closed "completed" 2026-10-06**: an embedded PDF blob "is rejected by the hosted-connector MCP client with `MCP error -32602: Invalid tools/call result`"; the `blob` field is gone by validation time. "The same response, byte for byte, is accepted when the same server is reached by the Claude Code engine client." — [anthropics/claude-code#94746](https://github.com/anthropics/claude-code/issues/94746)
- [ISSUE] Same failure for a custom remote connector in Claude Code on the web, filed 2026-09-13, closed "not planned" (stale) 2026-12-07; an absent `_meta` was also normalised to `null` and failed validation until the server sent `"_meta": {}`. — [anthropics/claude-code#93946](https://github.com/anthropics/claude-code/issues/93946)
- [ISSUE] Same failure, filed 2026-09-29, **still open**: "claude.ai's connector layer rejects the tool result with `-32602`… Reproduces in claude.ai chat and in Claude Code (desktop app) through the same custom connector", reproduced with Google's Cloud Storage remote MCP server. — [anthropics/claude-ai-mcp#1086](https://github.com/anthropics/claude-ai-mcp/issues/1086)
- [ISSUE] claude.ai web, filed 2026-07-03, open: an embedded `text/csv` blob produced "The tool returned an image in an unsupported format." The reporter adds that on "Claude Code / Claude Desktop with a local MCP proxy: the same tool call succeeds — the resource is correctly saved to disk as `text/csv`". — [anthropics/claude-ai-mcp#536](https://github.com/anthropics/claude-ai-mcp/issues/536)
- [ISSUE] Claude Desktop, filed 2026-05-14, open: embedded **text** resources (markdown, with `annotations.audience` including `user`) are "silently consumed into the LLM context" with no artifact or download. — [anthropics/claude-ai-mcp#287](https://github.com/anthropics/claude-ai-mcp/issues/287)
- [ISSUE] Feature request "Forward MCP EmbeddedResource blob to Anthropic API content blocks", filed 2026-06-29, closed "not planned" 2026-08-16 (title/state only). — [anthropics/claude-code#72271](https://github.com/anthropics/claude-code/issues/72271)
- [ISSUE] Title only: "GitHub MCP connector returns '[non-text content: resource]' instead of file body in voice mode only" (filed 2026-09-02, open) — suggests at least one surface replaces resource blocks with a placeholder. — [anthropics/claude-ai-mcp#972](https://github.com/anthropics/claude-ai-mcp/issues/972)

### Inferences
- Conflict to flag: #94746 is closed "completed" (2026-10-06) while the equivalent #1086 remains open and #93946 went stale; whether embedded blobs now pass through custom connectors on claude.ai is unresolved from public evidence. Treat blob embedding over a custom connector as unreliable.
- A 300 KB GPX as embedded text is roughly 300,000 characters (about 400,000 as base64), above the ~150,000-character hosted limit; even if it were accepted it would be spent as model context and still give the user no file. In Claude Code it would exceed 50,000 characters and be spilled to a `tool-results` file on the machine running Claude Code — which is a usable local file for CLI/IDE users (inference from the documented spill behaviour; the doc speaks of results "with no image content" and does not say how embedded-resource text is counted).
- Embedded resources are counted against the result size limits like any other content; nothing documents an exemption.

### Gaps
- What the hosted surfaces do with a result over ~150,000 characters (truncate, error, drop) is not stated on the page read.
- Claude Code's handling of non-image embedded blobs is undocumented; "saved to disk" comes from one issue reporter (#536).
- No data for mobile.

## 4. Anthropic's connector file-transfer feature (`io.modelcontextprotocol/files`)

### Takeaway
This is the one officially supported way for a tool to hand Claude a real file, but it is beta and explicitly **not available to custom connectors added by URL**: it requires a Connectors Directory listing, Anthropic-approved file hosts, MCP revision 2026-07-28, and an enabled account. For a non-linked connector Claude silently strips the files from the result.

### Cited Findings
- [DOC] Status: "File transfers are in beta and use an experimental MCP extension, File Uploads and Downloads (`io.modelcontextprotocol/files`). Expect breaking changes to the extension." — [Support file uploads and downloads](https://claude.com/docs/connectors/building/files.md)
- [DOC] Eligibility, verbatim: "**Directory listing**: Claude transfers files for connectors that people add from the Connectors Directory. The address that they connect to must exactly match an address on your listing. Adding your server by URL doesn't link the connector to your listing. If a connector isn't linked, Claude sends it no files and removes any files from its tools' results. Your server receives no error." — [Support file uploads and downloads](https://claude.com/docs/connectors/building/files.md)
- [DOC] Comparison table row: "**File transfers** — Directory connector: In beta, for a listing that meets the requirements — Custom connector: **Not available**". Also: "Claude doesn't transfer files for a listing with a URL pattern." — [Directory connectors vs custom connectors](https://claude.com/docs/connectors/building/directory-vs-custom.md)
- [DOC] User-facing help article (shows only "Updated this week"): the app "must be in the connectors directory, and its developer must have added file support. Custom connectors and MCP servers you add yourself don't work." (as summarised by the fetch tool; wording may differ slightly from the page) — [Send files to connected apps and save files from them](https://support.claude.com/en/articles/18534325-send-files-to-connected-apps-and-save-files-from-them)
- [DOC] Other requirements: one fixed server URL (no per-customer URL pattern); "serve MCP revision 2026-07-28 over Streamable HTTP"; a library supporting that revision; storage that "must serve a file to a `GET` request, in byte ranges if it can"; "Anthropic must approve the hosts that store your connector's files. Your connector needs at least one approved host, even if every file goes through your MCP server"; a Claude account with file transfers enabled (email `mcp-review@anthropic.com` for testing). Excluded organisations include those "with HIPAA settings, zero data retention, customer-managed encryption keys, an IP allowlist, or a default workspace that keeps data outside the US." — [Support file uploads and downloads](https://claude.com/docs/connectors/building/files.md)
- [DOC] What the server implements for a download: advertise the extension in `server/discover` (`capabilities.extensions["io.modelcontextprotocol/files"] = {}` for download-only); read each call's `_meta["io.modelcontextprotocol/clientCapabilities"].extensions[...]` to see whether `download` is declared; return a target in the result's `_meta["io.modelcontextprotocol/files"].downloads[]` with `name`, `mimeType`, `size`, optional SHA-256 `digest`, `url`, `credentials` ("omit" for a self-authorising signed URL, or "include" for a URL on the connector's own origin, fetched with the tool call's `Authorization` header). "Anthropic's servers get it from there." — [Support file uploads and downloads](https://claude.com/docs/connectors/building/files.md)
- [DOC] Fallback rule for calls that do not declare download: "respond without a download target. In `content`, say that no file was delivered and, if you can, where the user can get it." — [Support file uploads and downloads](https://claude.com/docs/connectors/building/files.md)
- [DOC] Limits: 10 files per download result; target URL up to 8,192 bytes; total `GET` time 290 seconds; the response returning a file "Under 1,000,000 bytes… The bytes at a target don't count". Help article: up to 500 MB per file. — [Support file uploads and downloads](https://claude.com/docs/connectors/building/files.md); [help article](https://support.claude.com/en/articles/18534325-send-files-to-connected-apps-and-save-files-from-them)
- [DOC] Surfaces and destination (help article, via fetch-tool summary): saving works in chats in the new Claude experience on web, Claude Desktop, and Claude for iOS and Android, and in Claude Code in the terminal, VS Code and on the web; not in incognito chats, scheduled tasks, or Remote Control sessions. In a chat "the file is saved to that chat, where you can open or download it"; in local Claude Code it goes to a connector-downloads folder under `~/.claude/projects` (deleted after 30 days by default). Rolling out gradually on Pro, Max and Ultra; off on Team/Enterprise until an Owner enables it; "The Free plan will follow." — [help article](https://support.claude.com/en/articles/18534325-send-files-to-connected-apps-and-save-files-from-them)
- [DOC] Claude Code side: file transfers need "an interactive local session", "Claude Code v2.1.333 or later", feature-flag fetching on, Code Mode off, no custom `ANTHROPIC_BASE_URL`, and a connector "added in claude.ai from the Anthropic Directory". — [Claude Code MCP docs](https://code.claude.com/docs/en/mcp)
- [SPEC] The extension is not part of the core spec or the official-extensions client matrix (which lists only MCP Apps, OAuth client credentials, enterprise-managed auth, Skills, Tasks, Events); it lives in a separate experimental repo. — [extension support matrix](https://github.com/modelcontextprotocol/modelcontextprotocol/blob/main/docs/extensions/client-matrix.mdx); [experimental-ext-file-uploads draft](https://github.com/modelcontextprotocol/experimental-ext-file-uploads/blob/main/specification/draft/file-uploads.md)

### Inferences
- A self-hosted, single-user server added by URL cannot use this path in December 2026. Becoming eligible means publishing a public Directory listing with a single shared URL and Anthropic host approval — a poor fit for a one-operator, one-Polar-account deployment.
- "Removes any files from its tools' results" most plausibly refers to the `_meta` download targets; the tool's ordinary `content` text is presumably kept, so implementing the extension defensively (target in `_meta`, plus text saying where to get the file when `download` is not declared) should degrade safely. This is my reading, not a quoted guarantee.
- The docs' "no copies" rule ("don't repeat the URL… elsewhere in the result… A copy can cause Claude to leave the file out or replace the result with an error") means a server cannot put the same signed URL both in a download target and in text for eligible clients; it must branch on the per-call declaration.
- The project's Go library (`mark3labs/mcp-go`) would also need 2026-07-28 support and `server/discover`; the Anthropic docs only list tested TypeScript and Python SDK versions.

### Gaps
- No statement of when the beta ends or whether custom connectors will become eligible.
- The help-article quotes above came through a summarising fetch; exact wording should be re-checked before being quoted in a final report.

## 5. Plain `https://` download URL in tool-result text

### Takeaway
I found no official documentation on how Claude's chat surfaces render a URL that Claude repeats from a tool result, and no documented restriction specific to connector-supplied links in chat text. The documented link controls are for MCP Apps (`ui/open-link` shows an "Open external link" confirmation modal, which custom connectors cannot bypass).

### Cited Findings
- [DOC] MCP Apps: "When your MCP App sends a `ui/open-link` request for a web URL, Claude shows an **Open external link** confirmation modal before navigating… If the user confirms, the link opens in a new tab." "Custom connectors and locally configured servers can't declare" an allowlist to skip it. — [Open external links from MCP Apps](https://claude.com/docs/connectors/building/mcp-apps/external-links.md)
- [DOC] Anthropic itself recommends a textual pointer as the fallback when no file can be delivered: "In `content`, say that no file was delivered and, if you can, where the user can get it." — [Support file uploads and downloads](https://claude.com/docs/connectors/building/files.md)
- [DOC] MCP Apps can save a file to the user's device without any link: `app.downloadFile` with embedded `text`/`blob` contents; "Claude asks the user to confirm before the download starts"; requires `@modelcontextprotocol/ext-apps` 1.1.2+; "Claude doesn't offer downloads everywhere that your view can appear, so check" `app.getHostCapabilities()?.downloadFile`; extensions such as `.exe`, `.bat`, `.js`, `.jar`, `.dmg`, `.lnk` are refused. Inside the sandboxed frame "no download starts from an `<a download>` link, a `blob:` URL, or a `data:` URL." — [Download files from your MCP App](https://claude.com/docs/connectors/building/mcp-apps/download-files.md)
- [DOC] The directory-vs-custom table lists no restriction on MCP App downloads for custom connectors (the listed differences are link allowlists, embedded sites, entry points, file transfers). — [Directory connectors vs custom connectors](https://claude.com/docs/connectors/building/directory-vs-custom.md)
- [ISSUE] Claude Code desktop app 2.1.255 (Windows), filed 2026-09-01, closed "completed" 2026-11-29: on an MCP Apps widget "'Download file' silently no-ops". — [anthropics/claude-code#91311](https://github.com/anthropics/claude-code/issues/91311)
- [ISSUE] Title only: "MCP Apps UI views from custom connector not rendering in Claude.ai (Android mobile web)", filed 2026-07-27, open. — [anthropics/claude-ai-mcp#714](https://github.com/anthropics/claude-ai-mcp/issues/714)

### Inferences
- A URL in tool text only reaches the user if the model repeats it in its reply; Claude's replies are Markdown, where links are normally clickable, so this is the most portable route across web/desktop/mobile — but that rendering behaviour is **not sourced** here, and it depends on the model reproducing a long signed URL exactly. Keep such URLs short (opaque single-use token, short expiry) and have the tool text ask Claude to show the link verbatim.
- The link must be fetchable by the user's browser without the MCP OAuth token (the browser will not send it), so the URL has to carry its own short-lived authorisation and the server should send `Content-Disposition: attachment` with a `.gpx` filename.
- For this project, which already ships MCP App UIs, `app.downloadFile` with the GPX as embedded `text` is the only officially documented "save to the user's device" path open to a custom connector. Its per-surface availability must be feature-detected at runtime, and the #91311 report shows it has been broken on at least one surface this autumn.

### Gaps
- No official statement on clickable-link rendering in Claude replies per surface, nor on any warning/interstitial for links originating from connector output.
- No documented size limit for `app.downloadFile` contents, and no list of the surfaces that advertise the `downloadFile` host capability (mobile, Cowork, Claude Code are unknown).

## 6. Can Claude's code-execution sandbox or Claude Code's shell fetch the URL?

### Takeaway
Possible but restricted: on claude.ai the code sandbox is reported to allow only "standard download sites" by default, so a self-hosted host is blocked until the user adds the domain; local Claude Code can fetch with the user's own network (subject to its optional Bash sandbox allowlist); Claude Code cloud sessions are limited by the environment's network policy.

### Cited Findings
- [ISSUE] claude.ai, filed 2026-11-30, open: "Since 'Allowed websites' arrived (Settings → Capabilities → Create and edit files), the default is 'Standard download sites only'. The sandbox refuses the request to [the connector's host] before it leaves… The only fix is for each user to find that setting and add the domain." The request asks Anthropic to let the sandbox reach an enabled connector's own origin — i.e. that is not the case today. — [anthropics/claude-ai-mcp#1376](https://github.com/anthropics/claude-ai-mcp/issues/1376)
- [DOC] (via search-result summary, page not opened) Claude Code's Bash sandbox routes network traffic through a proxy enforcing a domain allowlist; new domains trigger a permission prompt unless managed-domains-only is set. — [Claude Code sandboxing](https://code.claude.com/docs/en/sandboxing)
- [DOC] Custom connectors are reached "from Anthropic's infrastructure", so the MCP server must be public on port 443; the tool-call path and a sandbox/browser fetch are separate network paths. — [Add a connector that isn't in the directory](https://claude.com/docs/connectors/custom/add-unlisted.md)

### Inferences
- A user on claude.ai with code execution enabled could have Claude `curl` a signed GPX URL into the sandbox and then present the file for download, but only after adding the server's domain under Allowed websites; this is more fragile than simply clicking the link.
- In Claude Code (CLI/IDE) `curl -o route.gpx <url>` from the shell is the simplest reliable route and writes directly to the user's disk. In cloud sessions the file lands in the container and the host must be on the environment's allowlist (this research session's own cloud proxy blocked a non-allowlisted host, consistent with that).

### Gaps
- I did not find or open the official help-centre page describing "Allowed websites" / code-execution egress; the claim rests on one issue. No information on Cowork's sandbox egress rules.

## 7. Claude API MCP connector

### Takeaway
The Messages API MCP connector supports only tool calls and, per a community report, forwards only text from tool results.

### Cited Findings
- [DOC] "Of the feature set of the MCP specification, only tool calls are currently supported." Beta header `mcp-client-2025-11-20`; remote HTTP servers only (Streamable HTTP and SSE). — [MCP connector](https://platform.claude.com/docs/en/agents-and-tools/mcp-connector)
- [DOC] "Use the `mcp_servers` API parameter when you have remote servers accessible by URL and only need tool support. Use the client-side helpers when you need local servers, prompts, resources, or more control." — [MCP connector](https://platform.claude.com/docs/en/agents-and-tools/mcp-connector)
- [ISSUE] Filed 2026-09-01, open: an `image` block is replaced with the text "[MCP tool returned an image (format: image/png) but the Anthropic API doesn't currently support image responses]", with `is_error: false`. — [anthropics/claude-ai-mcp#969](https://github.com/anthropics/claude-ai-mcp/issues/969)

### Inferences
- `resource_link` and embedded resources will not be dereferenced by the API connector; an API developer who wants the file must run their own MCP client (or fetch a URL from text) in their application.

### Gaps
- No documented statement of what the API connector does with `resource_link`/`resource` blocks specifically (dropped, placeholder, or JSON-as-text).

## 8. Roadmap statements, changelog entries and tracking issues

### Takeaway
I found no roadmap or changelog commitment to act on `resource_link`. Tracking issues in `anthropics/claude-code` are all closed (mostly "not planned"/stale); related embedded-resource issues in `anthropics/claude-ai-mcp` are open without visible resolution. Anthropic's investment has gone into the file-transfer extension and MCP Apps downloads instead.

### Cited Findings
- `resource_link` issues in anthropics/claude-code and their state on 2026-12-07: [#2826](https://github.com/anthropics/claude-code/issues/2826) closed completed 2025-07-07; [#6099](https://github.com/anthropics/claude-code/issues/6099) closed not planned 2026-01-08; [#53453](https://github.com/anthropics/claude-code/issues/53453) closed not planned 2026-05-29; [#74712](https://github.com/anthropics/claude-code/issues/74712) closed not planned 2026-08-31.
- Embedded-resource issues: [claude-code#72271](https://github.com/anthropics/claude-code/issues/72271) closed not planned 2026-08-16; [claude-code#94746](https://github.com/anthropics/claude-code/issues/94746) closed completed 2026-10-06; [claude-code#93946](https://github.com/anthropics/claude-code/issues/93946) closed not planned 2026-12-07; [claude-ai-mcp#287](https://github.com/anthropics/claude-ai-mcp/issues/287) open since 2026-05-14; [claude-ai-mcp#536](https://github.com/anthropics/claude-ai-mcp/issues/536) open since 2026-07-03; [claude-ai-mcp#1086](https://github.com/anthropics/claude-ai-mcp/issues/1086) open since 2026-09-29; [claude-ai-mcp#753](https://github.com/anthropics/claude-ai-mcp/issues/753) closed duplicate 2026-10-12.
- [DOC] The only forward-looking statement found: Claude doesn't yet support "Advanced or draft capabilities, apart from file transfers, which are in beta", and file transfers are "rolling out gradually" with the Free plan to follow. — [Build an MCP server for Claude](https://claude.com/docs/connectors/building/index.md); [help article](https://support.claude.com/en/articles/18534325-send-files-to-connected-apps-and-save-files-from-them)

### Inferences
- The pattern (issues going stale, docs steering authors to the files extension and to `app.downloadFile`) suggests `resource_link` dereferencing is not a near-term priority; that is a reading of the evidence, not an Anthropic statement.

### Gaps
- The Claude Code CHANGELOG was not searched (repo file access was unavailable in this session), so a changelog entry about resource links or blob handling may exist that I did not see.
- Issue comments were unreadable, so maintainer explanations and any linked fix versions are missing.

## Bottom line for the decision (inference, drawing on the sections above)

- A `resource_link` will **not** deliver a ~300 KB GPX to the user on any Claude surface today; it is undocumented, reported as dropped, and has interfered with MCP App widgets on claude.ai.
- The official file path (`io.modelcontextprotocol/files`) is closed to custom connectors.
- Embedding the GPX in the result exceeds the ~150,000-character hosted limit and binary embedding through custom connectors is unreliable.
- Options that remain for a self-hosted custom connector, in rough order of portability: (1) return a short-lived, self-authorising `https://` download URL in text for Claude to show the user (rendering behaviour unsourced but conventional); (2) offer an export button in the existing MCP App via `app.downloadFile` with the GPX as embedded text, feature-detected per host; (3) for Claude Code users, let Claude fetch the URL with the shell or rely on the documented spill-to-file of large text results.
