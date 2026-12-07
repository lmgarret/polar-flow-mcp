# Open WebUI support for MCP `resource_link` and file-returning MCP tool results (state: 7 Dec 2026)

Versions / commits read (shallow clones, read only, nothing executed):

- open-webui/open-webui `main` @ `926f826eaef6179c092a936eede6c7363e425975` (25 Nov 2026) = **v0.13.5** (`package.json`, CHANGELOG top entry). Backend pins `mcp==2.3.0` (official Python SDK); frontend pins `@modelcontextprotocol/ext-apps` 2.0.4.
- open-webui/mcpo `main` @ `8b498e5b756048d9139705cf2c516b4d837badb5` (29 Nov 2026) = **v0.0.22**.
- open-webui/docs `main` @ `dfe7f3e5df09df7106bc415fad63e1180409bd11` (7 Dec 2026).

Link shorthand used below: `OWUI/` = `https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/`, `MCPO/` = `https://github.com/open-webui/mcpo/blob/8b498e5b756048d9139705cf2c516b4d837badb5/`, `DOCS/` = `https://github.com/open-webui/docs/blob/dfe7f3e5df09df7106bc415fad63e1180409bd11/`. Line numbers are from those commits.

Access limits of this research session: `docs.openwebui.com` was not fetched (docs repo read instead). GitHub issue *bodies and metadata* were read through the public search API; issue **comments** and PR diffs could not be fetched (repo REST endpoints and github.com HTML returned 403 through the session proxy), so maintainers' replies are not quoted anywhere below.

## 1. Current state of native MCP in Open WebUI (version, transports, auth, MCP features)

### Takeaway
Native MCP exists since v0.6.31, is Streamable HTTP only (stdio only through the per-user Tether desktop app, SSE never), and supports None/Bearer/Session/SSO-OAuth/OAuth 2.1 with DCR/OAuth 2.1 static. It is a **tools-centric** client: tools, server instructions, elicitation, `structuredContent`, and (since v0.13.0) MCP Apps. `resources/list` and `resources/read` are called **only on behalf of an MCP App iframe**; there is no resource browser, no MCP prompts, and nothing in the chat pipeline dereferences a resource.

### Cited Findings
- Docs: "Open WebUI natively supports MCP (Model Context Protocol) starting in v0.6.31." — [DOCS/docs/features/extensibility/mcp.mdx L6-9](https://github.com/open-webui/docs/blob/dfe7f3e5df09df7106bc415fad63e1180409bd11/docs/features/extensibility/mcp.mdx)
- Docs: "Open WebUI connects to MCP servers over Streamable HTTP only. It never opens an SSE connection"; FAQ "Native MCP support in Open WebUI is Streamable HTTP only"; stdio servers only via Tether (per user) or bridged instance-wide via mcpo. — [mcp.mdx L289-333](https://github.com/open-webui/docs/blob/dfe7f3e5df09df7106bc415fad63e1180409bd11/docs/features/extensibility/mcp.mdx)
- Code confirms: the only transports constructed are `streamable_http_client(url, http_client=http_client, max_sse_event_size=None)` or the Tether transport; no `sse_client`/`stdio_client` import exists anywhere in `backend/open_webui`. — [OWUI/backend/open_webui/utils/mcp/client.py L155-172](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/backend/open_webui/utils/mcp/client.py)
- Protocol: the SDK `Client` runs in `mode='auto'`, probing `server/discover` for the stateless 2026-07-28 protocol and falling back to the `initialize` handshake (code comment, client.py L163-166); CHANGELOG: "MCP protocol 2026-07-28. MCP connections now also work with servers that speak the stateless 2026-07-28 protocol version" (v0.12.4 section). — [OWUI/CHANGELOG.md](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/CHANGELOG.md)
- Auth modes (docs L78-86, matching `auth_type` values `none`, `bearer`, `session`, `system_oauth`, `oauth_2.1`, `oauth_2.1_static` in code): None; Bearer (one static key for everyone); Session (user's Open WebUI session token); OAuth (user's SSO token); "OAuth 2.1: Uses Dynamic Client Registration (DCR)"; "OAuth 2.1 (Static)": pre-created client id/secret. — [mcp.mdx L78-86](https://github.com/open-webui/docs/blob/dfe7f3e5df09df7106bc415fad63e1180409bd11/docs/features/extensibility/mcp.mdx); [OWUI/backend/open_webui/utils/tools.py L156-176, L265-268](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/backend/open_webui/utils/tools.py)
- OAuth details in docs: RFC 9728 protected-resource metadata discovery, RFC 8707 `resource` parameter (Automatic/Include/Omit), fallback to default `/authorize`, `/token`, `/register` when no discovery doc; `WEBUI_SECRET_KEY` must be stable or OAuth tokens fail to decrypt after restart. — [mcp.mdx L16-17, L88-108, L181-185](https://github.com/open-webui/docs/blob/dfe7f3e5df09df7106bc415fad63e1180409bd11/docs/features/extensibility/mcp.mdx)
- Adding MCP servers to the instance is admin-only (Admin Settings > Integrations); users can add their own only through Tether. — [mcp.mdx L45-51, L345](https://github.com/open-webui/docs/blob/dfe7f3e5df09df7106bc415fad63e1180409bd11/docs/features/extensibility/mcp.mdx)
- Features implemented in `MCPClient`: `list_tools` (paginated), `call_tool`, `instructions` (appended to the system prompt per docs L245-247), `elicitation_callback` (form and URL mode), `structuredContent` merge, and the `io.modelcontextprotocol/ui` extension advertised with `mimeTypes: ['text/html;profile=mcp-app']`. `list_resources`/`read_resource` wrappers exist; no `list_prompts`/`get_prompt` call exists in the backend (grep of `backend/open_webui` returns only Open WebUI's own prompt-library routes). Code comment: `# TODO: handle output_schema if needed`. — [client.py L93-126, L167-216, L331-353](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/backend/open_webui/utils/mcp/client.py)
- The only callers of `read_resource` / `list_resources`: `MCPClient.read_ui_resource` (fetching a tool's `ui://` app HTML, ≤ 5 MB) and the endpoint `POST /api/v1/tools/id/{id}/mcp/app/rpc`, whose `method` is restricted to `Literal['tools/call', 'resources/read', 'resources/list', 'ui/resource']`, which requires an HMAC "binding" for (server, tool) and refuses unless the originating tool has a `ui://` resource: `if not origin or not ui_resource_uri(origin) or not tool_visible_to(origin, 'model'): raise HTTPException(status_code=403, detail='App tool is unavailable')`. — [OWUI/backend/open_webui/routers/tools.py L292-365](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/backend/open_webui/routers/tools.py); [client.py L300-329](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/backend/open_webui/utils/mcp/client.py)
- MCP Apps arrived in v0.13.0 (2 Nov 2026): "MCP Apps in chat. Tools from MCP servers that come with an interactive app now show that app right in the chat after they run, in a sandboxed frame…". App-initiated chat messages: v0.13.1. App file downloads: v0.13.5 (see section 3). — [OWUI/CHANGELOG.md](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/CHANGELOG.md)
- An MCP tool receives only the tool name and model-written arguments (no `__files__`, `__user__`, etc.), plus the auth token and configured headers. — [mcp.mdx L225-239](https://github.com/open-webui/docs/blob/dfe7f3e5df09df7106bc415fad63e1180409bd11/docs/features/extensibility/mcp.mdx)

### Inferences
- "Resources" in Open WebUI are not a user-facing concept: a user cannot browse, attach or download a server resource except through an MCP App that asks the host to do it.
- A server that speaks OAuth with DCR (as this project's `internal/auth` does) or a static bearer key fits the documented auth modes; no evidence of an incompatibility was looked for or found beyond the docs.

### Gaps
- The docs page does not enumerate "supported MCP features" in one list; the "tools only + apps" conclusion is from code reading (absence of prompt/resource calls), not from a maintainer statement.
- The exact release in which elicitation landed was not pinned.

## 2. Code path from `CallToolResult` to model and UI, per content block type (native MCP)

### Takeaway
`process_tool_result` in `backend/open_webui/utils/middleware.py` has branches for `text`, `image`, `audio` and `resource` only. A **`resource_link` block matches no branch and is silently dropped** — neither the model nor the UI sees it (unless the tool has an MCP App, which receives the raw result). An embedded **text** resource (e.g. GPX XML) is passed to the model as text — the whole file goes into the context, and nothing is offered to the user. An embedded **non-image blob** becomes a one-line placeholder and the bytes are discarded. Only images are stored in the file store and rendered.

### Cited Findings
- Step 1 — raw result: `call_tool_raw` returns `result.model_dump(mode='json', by_alias=True, exclude_none=True)`; `normalize_tool_result` takes `list(result_dict['content'])`, raises on `isError` with the joined text blocks, and appends `{'type': 'text', 'text': <structuredContent JSON>}` unless a text block already carries the same JSON. If the tool definition has a `ui://` resource URI, `call_tool` returns `MCPAppResult(embed={'type': 'mcp_app', …, 'arguments': function_args, 'result': raw}, context=context)`; the comment says "Keep the raw result intact for the app". — [client.py L218-298](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/backend/open_webui/utils/mcp/client.py)
- Step 2 — per-block handling, quoted from `process_tool_result` (middleware.py L895-950, `tool_type == 'mcp'`):

  ```python
  if item.get('type') == 'text':
      text = item.get('text', '')
      ... text = JSONCodec.loads(text)  # falls back to the raw string
      tool_response.append(text)
  elif item.get('type') in ['image', 'audio']:
      file_url = await get_file_url_from_base64(request,
          f'data:{item.get("mimeType")};base64,{item.get("data", item.get("blob", ""))}', {...}, user)
      tool_result_files.append({'type': item.get('type', 'data'), 'url': file_url})
  elif item.get('type') == 'resource':
      resource = item.get('resource', {})
      text = resource.get('text', '')
      if isinstance(text, str) and text:
          ... tool_response.append(text)
      elif resource.get('blob'):
          resource_mime_type = resource.get('mimeType') or 'application/octet-stream'
          if resource_mime_type.startswith('image/'):
              tool_result_files.append({'type': 'image', 'url': f'data:{resource_mime_type};base64,{resource_blob}'})
          else:
              resource_uri = resource.get('uri', 'resource')
              tool_response.append(f'[Resource: {resource_uri}] (binary data, mimeType: {resource_mime_type})')
      elif resource.get('uri'):
          tool_response.append(resource.get('uri'))
  tool_result = tool_response[0] if len(tool_response) == 1 else tool_response
  ```
  There is no `elif item.get('type') == 'resource_link'` and no `else`. — [OWUI/backend/open_webui/utils/middleware.py L770-995](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/backend/open_webui/utils/middleware.py)
- The string `resource_link` / `ResourceLink` occurs nowhere in `backend/open_webui/**/*.py` (grep at the commit above). In the frontend, the only handling of a resource-link-shaped item is inside the MCP App download handler (section 3).
- Step 3 — after the loop: a list becomes `{'results': [...]}` and is JSON-dumped to a string for the model (L967-971); `tool_result_files` are emitted as a `files` event and `tool_result_embeds` as an `embeds` event (L1195-1219, legacy path) or attached to the function-call output (L6119-6145, native path). — [middleware.py](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/backend/open_webui/utils/middleware.py)
- File-store coverage: `get_file_url_from_base64` stores only images and `audio/wav`, and returns `None` for everything else:

  ```python
  if BASE64_IMAGE_URL_PREFIX.match(base64_file_string): return await get_image_url_from_base64(...)
  elif 'data:audio/wav;base64' in base64_file_string: return await get_audio_url_from_base64(...)
  return None
  ```
  — [OWUI/backend/open_webui/utils/files.py L201-206](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/backend/open_webui/utils/files.py)
- UI rendering of tool-call files: `ToolCallDisplay.svelte` renders only images (`file.type === 'image' || content_type startsWith 'image/'` → `<Image>`); no branch for audio or generic files. The message-level file strip in `ResponseMessage.svelte` renders only entries whose `type` is `image`, `video` or `file` (`FileItem` for `file`); the MCP path never produces `type: 'file'`. — [OWUI/src/lib/components/common/ToolCallDisplay.svelte L518-533](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/src/lib/components/common/ToolCallDisplay.svelte); [OWUI/src/lib/components/chat/Messages/ResponseMessage.svelte L803-831](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/src/lib/components/chat/Messages/ResponseMessage.svelte)
- Images also reach the model: native path adds `{'type': 'input_image', 'image_url': …}` output parts (middleware.py L6130-6145); CHANGELOG "MCP tool images reach the model" (v0.12.0 section). — [middleware.py](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/backend/open_webui/utils/middleware.py)
- History: v0.10.0 (29 Jun 2026) "MCP resource results come through. Tool results that return resource content — including binary blobs and URI references — are no longer silently dropped, and image results are attached as files. #25260, #24038" — i.e. before v0.10.0 even `type: resource` blocks were dropped; the "URI reference" there is an embedded resource with only a `uri`, not a `resource_link` block. — [OWUI/CHANGELOG.md](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/CHANGELOG.md)
- Independent confirmation of the blob behaviour (bug report, v0.12.3 + dev, with a repro table): "MCP embedded resource, PPTX blob → shown to the user: nothing; tool result the model gets: `[Resource: file:///out/Quarterly.pptx] (binary data, mimeType: …)`; stored: nothing"; "`get_file_url_from_base64` handles `image/*` and `audio/wav` and returns `None` otherwise". — [open-webui#33075](https://github.com/open-webui/open-webui/issues/33075)

Summary table (native MCP, v0.13.5, code-derived):

| Block in `CallToolResult.content` | Model sees | User sees | Stored |
|---|---|---|---|
| `text` | the text (JSON-parsed if valid JSON) | collapsed tool call "Output" in a `<pre>` | in chat |
| `image` | image part + (no text) | image under the tool call | Open WebUI file store |
| `audio` | nothing | nothing (no audio branch in UI) | file store only if `audio/wav`; otherwise URL is `None` |
| `resource` with `text` | full text | tool call output only | in chat |
| `resource` with `image/*` blob | image | image | file store (via `store_tool_result_image`) |
| `resource` with other blob | `[Resource: <uri>] (binary data, mimeType: <mime>)` | that placeholder only | bytes discarded |
| `resource` with only `uri` | the URI string | tool call output only | in chat |
| `resource_link` | **nothing** | **nothing** | nothing (raw result kept only inside an MCP App embed, if the tool has one) |
| `structuredContent` | appended as JSON text unless duplicated | tool call output | in chat |

### Inferences
- A tool that returns *only* a `resource_link` yields an empty tool result for the model on Open WebUI (empty list → `{"results": []}`), which will likely confuse the model. A text block alongside the link is necessary for Open WebUI even if other clients handle the link.
- Returning a ~300 KB GPX as an embedded text resource would push roughly 300 KB of XML (on the order of 100k tokens) into the model context on Open WebUI (no limit by default, section 4) without giving the user a download — the worst of both outcomes. Returning it as a base64 blob with `application/gpx+xml` is cheap for the model (one placeholder line) but delivers nothing to the user.

### Gaps
- Not run end-to-end; behaviour is from static reading of v0.13.5 plus the issue's repro table for v0.12.3.
- Whether the MCP Python SDK 2.3.0 `model_dump` could rename the `resource_link` discriminator was not checked against SDK source; the middleware would drop it under any name other than the four handled ones.

## 3. Does Open WebUI call `resources/read`? Is there a UI for a tool-produced downloadable file?

### Takeaway
Yes, but only inside **MCP Apps**. Since v0.13.5 an MCP App can call the host's download-file request with embedded resources or resource links; Open WebUI shows a "Download" confirmation, then saves embedded content directly, opens `http(s)` links in a new tab, and for any other URI calls `resources/read` on the server (through the backend, with the connection's auth) and saves each returned content via `saveAs`. Outside MCP Apps there is no download UI for MCP tool output other than images.

### Cited Findings
- CHANGELOG v0.13.5 (25 Nov 2026): "Download files from apps inside chat. An app embedded in a conversation through the Model Context Protocol (MCP) can offer a file, such as a generated report, for download. Review the names or links and save the files directly from the chat where the app produced them." — [OWUI/CHANGELOG.md L51](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/CHANGELOG.md)
- Host capabilities advertised to the app: `{ openLinks: {}, downloadFile: {}, message: { text: {} }, serverTools: {}, serverResources: {}, sandbox: { csp: … } }`; iframe `sandbox="allow-scripts allow-downloads allow-popups"`. — [OWUI/src/lib/components/chat/Messages/MCPApp.svelte L113-125, L282](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/src/lib/components/chat/Messages/MCPApp.svelte)
- Download handler, quoted:

  ```js
  bridge.ondownloadfile = async ({ contents }, extra) => {
      const text = contents.map((item) => (item.type === 'resource' ? resourceName(item.resource.uri) : item.uri)).join('\n');
      if (!text || !(await requestConfirmation($i18n.t('Download'), text, signal))) return { isError: true };
      for (const item of contents) {
          if (item.type === 'resource') { saveResource(item.resource); }
          else if (/^https?:/i.test(item.uri)) { openLink(item.uri); }
          else { const result = await rpc('resources/read', { uri: item.uri }, signal); result.contents.forEach(saveResource); }
      }
      return {};
  };
  ```
  `saveResource` builds a `Blob` from `resource.blob` (base64-decoded) or `resource.text` with `resource.mimeType` and saves it under the last path segment of the URI (`resourceName`, fallback `download`). — [MCPApp.svelte L95-110, L172-191](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/src/lib/components/chat/Messages/MCPApp.svelte)
- The app also gets `bridge.onreadresource` → `rpc('resources/read', …)`, `onlistresources`, `onopenlink` (http/https only, no credentials in URL, `window.open(..., '_blank', 'noopener,noreferrer')`), and receives the raw tool input and result: `bridge.sendToolInput({ arguments: app.arguments }); bridge.sendToolResult(app.result)`. — [MCPApp.svelte L87-93, L150-171, L199-204](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/src/lib/components/chat/Messages/MCPApp.svelte)
- Docs: "The app can read and list the server's resources, open http and https links in a new tab, call the server's tools and send messages to the chat… An app can also offer files to download. A Download dialog lists the files and links first. Once you confirm, each file is saved and an http or https link opens in a new tab." App conditions: tool `_meta.ui.resourceUri` → `ui://` resource of type `text/html;profile=mcp-app`, up to 5 MB; requires a stable `WEBUI_SECRET_KEY`. — [mcp.mdx L258-264](https://github.com/open-webui/docs/blob/dfe7f3e5df09df7106bc415fad63e1180409bd11/docs/features/extensibility/mcp.mdx)
- Backend side of that `resources/read`: the `/mcp/app/rpc` endpoint opens a fresh MCP connection as the viewing user (`connect_mcp_server(request, server_id, user, {})`), 60 s overall timeout, then `client.read_resource(params['uri'])` and disconnects; a new session per RPC. — [routers/tools.py L325-365](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/backend/open_webui/routers/tools.py)
- `MCP_INITIALIZE_TIMEOUT` (default 10 s) "now also limits listing tools and reading resources on MCP servers" (CHANGELOG v0.12.4 section); docs L279 repeat it. — [OWUI/CHANGELOG.md](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/CHANGELOG.md)

### Inferences
- This is the one clean, spec-shaped route on Open WebUI ≥ 0.13.5 for a self-hosted MCP server: the tool carries an MCP App (this project already ships `go:embed`ed MCP-app UIs); the tool result includes a `resource_link` (dropped for the model, but delivered intact to the app via the tool-result notification); the app's "Download GPX" button sends the download-file request with that link; Open WebUI calls `resources/read` over the authenticated MCP connection and saves the file in the browser. No public URL and no base64 in model context are needed. A 300 KB GPX is far below any limit seen in this path (the 5 MB cap applies to the app HTML, not to downloaded resources).
- Because each app RPC opens a new MCP session, the resource URI must be resolvable statelessly (e.g. encode the route/session id in the URI); a resource that exists only in the session that ran the tool would not be found.
- If the link's URI is `https://`, Open WebUI does not proxy it: it opens the URL in a new tab, so that URL must be reachable and authorised from the user's browser.

### Gaps
- Not tested live; in particular the file name (last URI path segment, so the URI should end in `something.gpx`), and behaviour with the Tether transport, are from code reading.
- No evidence was found of any plan to show `resource_link` blocks as download chips for tools without an app.

## 4. Tool-result size handling

### Takeaway
There is no default truncation of tool output sent to the model. An optional admin cap (`TOOL_OUTPUT_MAX_CHARS`, unset by default) cuts the result and appends a note. The UI previews only the first 10,000 characters of a non-JSON result until expanded. MCP messages larger than 1 MB work since v0.12.x.

### Cited Findings
- Code: `max_chars = await Config.get('tools.output_max_chars'); if max_chars and tool_result and len(tool_result) > max_chars: note = f'Truncated: {len(tool_result)} characters, limit {max_chars}' … tool_result = f'{tool_result[:max_chars]}\n\n[{note}]'`; when the chat has a "machine" (Open Terminal) the full result is saved there and the path is added to the note. — [middleware.py L983-993](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/backend/open_webui/utils/middleware.py)
- Docs: `TOOL_OUTPUT_MAX_CHARS` — "Default: empty, which means no limit"; configurable at Settings > General > Tool Output Limit. — [DOCS/docs/reference/env-configuration.mdx L522-527](https://github.com/open-webui/docs/blob/dfe7f3e5df09df7106bc415fad63e1180409bd11/docs/reference/env-configuration.mdx); [DOCS/docs/features/extensibility/plugin/tools/index.mdx L147](https://github.com/open-webui/docs/blob/dfe7f3e5df09df7106bc415fad63e1180409bd11/docs/features/extensibility/plugin/tools/index.mdx)
- Transport size: `max_sse_event_size=None`; CHANGELOG (v0.12.x section): "Large MCP tool lists. MCP servers whose tool list or a single tool result is larger than 1 MB connect and answer again… instead of failing with 'Failed to connect to MCP server'. #34421, #34201". — [client.py L162](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/backend/open_webui/utils/mcp/client.py); [OWUI/CHANGELOG.md](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/CHANGELOG.md)
- UI: `const RESULT_PREVIEW_LIMIT = 10000;` with an expand button showing the character count. — [ToolCallDisplay.svelte L57, L493-507](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/src/lib/components/common/ToolCallDisplay.svelte)
- Timeouts: tool calls use `AIOHTTP_CLIENT_TIMEOUT_TOOL_SERVER` (no timeout if unset/≤0 → `math.inf`). — [client.py L225-230](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/backend/open_webui/utils/mcp/client.py)

### Inferences
- With defaults, a 300 KB text payload in a tool result is forwarded whole to the model provider; the provider's context limit, not Open WebUI, is what stops it.

### Gaps
- None material.

## 5. `mcpo` (MCP-to-OpenAPI proxy): mapping per content type, and what Open WebUI does with the response

### Takeaway
mcpo ≥ 0.0.21 flattens every block into a JSON value: text → text/JSON, image and audio → `data:` URL string, `resource_link` → the bare URI string, embedded text resource → its text, embedded blob → `data:<mime>;base64,…` string. Open WebUI's OpenAPI path then gives the URI/text to the model as plain tool output and has no download UI: non-image `data:` URIs are either stored in the chat as an unrendered `{type:'data'}` entry (when part of a list) or — by my reading — passed to the model as a raw base64 string (when the single item). mcpo is strictly worse than native MCP for file delivery, and mcpo has no MCP Apps and no `resources/read`.

### Cited Findings
- mcpo code, quoted in full:

  ```python
  def process_tool_response(result: CallToolResult) -> list:
      for content in result.content:
          if isinstance(content, types.TextContent): ... response.append(text)   # json.loads if possible
          elif isinstance(content, types.ImageContent): response.append(f"data:{content.mimeType};base64,{content.data}")
          elif isinstance(content, types.AudioContent): response.append(f"data:{content.mimeType};base64,{content.data}")
          elif isinstance(content, types.ResourceLink): response.append(str(content.uri))
          elif isinstance(content, types.EmbeddedResource):
              resource = content.resource
              if isinstance(resource, types.TextResourceContents): response.append(resource.text)
              else: response.append(f"data:{mime_type};base64,{resource.blob}")
      return response
  ```
  and the endpoint returns `response_data[0] if len(response_data) == 1 else response_data`; `isError` → HTTP 500 with the first text block as `detail.message`. — [MCPO/src/mcpo/utils/main.py L87-114, L452-470](https://github.com/open-webui/mcpo/blob/8b498e5b756048d9139705cf2c516b4d837badb5/src/mcpo/utils/main.py)
- mcpo CHANGELOG v0.0.21 (25 Nov 2026): "Embedded Resources, Audio and Resource Links in Tool Results: Tools that return a file, audio or a resource link now give the model the actual content, with text as text, binary data and audio as data URLs and links as their URL, where mcpo used to return a placeholder or drop the result." Previous release was 0.0.20 (27 Feb 2026). — [MCPO/CHANGELOG.md](https://github.com/open-webui/mcpo/blob/8b498e5b756048d9139705cf2c516b4d837badb5/CHANGELOG.md)
- mcpo upstream transports: `stdio` (default), `sse`, `streamable-http`; config supports `oauth`. — [MCPO/README.md](https://github.com/open-webui/mcpo/blob/8b498e5b756048d9139705cf2c516b4d837badb5/README.md)
- Open WebUI's OpenAPI executor: JSON responses are parsed; `text/*` responses returned as text; any other content type is turned into `data:{content_type};base64,{b64}`; returns `(response_data, response_headers)`. — [OWUI/backend/open_webui/utils/tools.py L1940-2080](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/backend/open_webui/utils/tools.py)
- Open WebUI's handling of that result (`else: # OpenAPI` branch): list items that are `data:` strings and not images are moved to `tool_result_files` as `{'type': 'data', 'content': item}`; image data URIs are extracted by `extract_base64_images` and replaced with `[image]`; a top-level string starting with `data:image/` becomes an image file. There is no handling for a top-level non-image `data:` string. — [middleware.py L886-965](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/backend/open_webui/utils/middleware.py)
- `{type: 'data'}` entries are not rendered: the message file strip filters to `['image', 'video', 'file']`. Confirmed by the bug report: "an OpenAPI or workspace tool returning a non-image `data:` URI has it moved into the result's files as `{"type": "data", "content": "data:…;base64,…"}`. That entry is saved with the message, but no part of the UI renders it. With a 5 MB document the stored chat grows to about 6.7 MB." — [ResponseMessage.svelte L803-808](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/src/lib/components/chat/Messages/ResponseMessage.svelte); [open-webui#33075](https://github.com/open-webui/open-webui/issues/33075)
- Docs describe mcpo as the bridge for stdio/SSE servers, added as an **OpenAPI** connection; they say nothing about files/resources through it. — [DOCS/docs/features/extensibility/plugin/tools/openapi-servers/mcp.mdx](https://github.com/open-webui/docs/blob/dfe7f3e5df09df7106bc415fad63e1180409bd11/docs/features/extensibility/plugin/tools/openapi-servers/mcp.mdx)

Resulting behaviour through mcpo 0.0.22 + Open WebUI 0.13.5 (derived):

| MCP block | mcpo JSON value | Open WebUI: model | Open WebUI: user |
|---|---|---|---|
| `text` | text / parsed JSON | text | tool call output |
| `image` | `data:image/…` string | `[image]` + image part | image |
| `audio` | `data:audio/…` string | (in a list) removed; (alone) raw string | nothing |
| `resource_link` | URI string | the URI as text | URI visible only in collapsed tool output, not clickable |
| embedded text resource | the text | full text | tool call output |
| embedded blob (e.g. GPX as blob) | `data:<mime>;base64,…` | in a list: removed from model view, kept as unrendered `{type:'data'}`; alone: raw base64 string to the model | nothing downloadable |

### Inferences
- Through mcpo a `resource_link` at least survives as text (unlike native MCP), so the model can repeat an `https://` URL to the user; a non-http URI (`polar://…`) is useless there because nothing can read it.
- Since Open WebUI speaks Streamable HTTP natively and this project's server already serves it, mcpo adds nothing for the file-delivery goal.

### Gaps
- The "single non-image `data:` string goes to the model as raw base64" case is my reading of `process_tool_result` (no branch catches it); the issue's repro table covers only the list/`files` variant. Not executed.

## 6. Plain `https://` URL or markdown link in a tool's text result

### Takeaway
The tool result itself is shown only inside a collapsed tool-call panel as preformatted text (`<pre>`), so a URL there is not a clickable link. The user gets a clickable link only if the **model repeats** the URL (or a markdown link) in its reply, which Open WebUI renders as markdown with `target="_blank"`. The exception is an MCP App, which can open links or trigger downloads itself.

### Cited Findings
- Tool output rendering: object results as `<pre>{JSON.stringify(parsedResult, null, 2)}</pre>`, string results as `<pre class="… whitespace-pre-wrap break-words font-mono">`; no markdown or link component. — [ToolCallDisplay.svelte L474-500](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/src/lib/components/common/ToolCallDisplay.svelte)
- Assistant message links render with `target="_blank"`. — [OWUI/src/lib/components/chat/Messages/Markdown/MarkdownInlineTokens.svelte L117-127](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/src/lib/components/chat/Messages/Markdown/MarkdownInlineTokens.svelte)
- Text blocks are passed to the model verbatim (section 2), so a URL in text does reach the model on both native MCP and mcpo.
- The issue report notes models giving confused answers when no link is available ("it says it received no download link and asks the user to look in their attachments"). — [open-webui#33075](https://github.com/open-webui/open-webui/issues/33075)

### Inferences
- The lowest-common-denominator fallback for Open WebUI without an app (or < 0.13.5): return a short-lived, unguessable `https://` download URL in a text block, with wording that tells the model to show it to the user as a markdown link. It depends on the model complying, and the URL must be fetchable by the user's browser without the MCP bearer/OAuth token (so it needs its own signed-URL auth and an HTTP route on the server). Long signed URLs may be mangled by weaker models.

### Gaps
- Whether Open WebUI auto-linkifies bare URLs in assistant text was not verified in the markdown extension code (GFM autolink is the usual behaviour; treat as unverified).

## 7. Issues, discussions and PRs about resource_link, MCP resources and tool-returned files

### Takeaway
There is no open-webui issue or PR whose subject is `resource_link`. The most on-point report (#33075, "non-image files returned by tools never reach the user") was closed the day it was filed, and the behaviour it describes is still in v0.13.5 code; no CHANGELOG entry references it. In mcpo, a resources feature request (#134) and a resources/templates PR (#206) have been open since 2025; result-side support for embedded resources and resource links shipped in mcpo 0.0.21.

### Cited Findings
- GitHub search `repo:open-webui/open-webui resource_link`: 1 issue, 0 PRs (search run 7 Dec 2026 via the public search API). The hit: [#32041](https://github.com/open-webui/open-webui/issues/32041) "feat: Avoid requiring MCP servers to call back into Open WebUI to publish sources" — open, label `enhancement`, created 7 Oct 2026, 3 comments, last updated 23 Nov 2026. It argues an MCP server should not need an Open WebUI credential to attach provenance/citations to a tool result.
- [#33075](https://github.com/open-webui/open-webui/issues/33075) "issue: non-image files returned by tools never reach the user (MCP blob resources become a text note, data URIs stay as base64 in the chat)" — label `bug`, created and closed 24 Oct 2026 (state reason `completed`), 2 comments. Reported on v0.12.3 and dev. Requested behaviour: "A file a tool returns is stored as an Open WebUI file (like tool images already are…) and shown to the user as a file item at the tool call, so it can be previewed and downloaded."
- The v0.13.5 code still contains the exact placeholder that issue describes (`[Resource: {resource_uri}] (binary data, mimeType: …)`, middleware.py L946-949) and `get_file_url_from_base64` still returns `None` for non-image/non-wav; `grep 33075 CHANGELOG.md` → no match. — [middleware.py](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/backend/open_webui/utils/middleware.py); [OWUI/CHANGELOG.md](https://github.com/open-webui/open-webui/blob/926f826eaef6179c092a936eede6c7363e425975/CHANGELOG.md)
- Earlier work: [#24038](https://github.com/open-webui/open-webui/issues/24038) / [#25260](https://github.com/open-webui/open-webui/pull/25260) are credited in the v0.10.0 CHANGELOG for "MCP resource results come through" (embedded resources no longer dropped). [#24413](https://github.com/open-webui/open-webui/issues/24413) (EmbeddedResource with `uri: null` fails validation) was closed as not planned (May 2026).
- mcpo: [#134](https://github.com/open-webui/mcpo/issues/134) "feat: mcp resources" — open since 14 May 2025, 5 comments; [PR #206](https://github.com/open-webui/mcpo/pull/206) "feat: Resource and resource templates support" — open, unmerged, last updated Oct 2025; [PR #155](https://github.com/open-webui/mcpo/pull/155) "feat: implement mcp resource" — closed; [PR #205](https://github.com/open-webui/mcpo/pull/205) "feat: support embedded resource" — closed (not merged per search metadata); [#270](https://github.com/open-webui/mcpo/issues/270) "github-mcp-server causes 'Embedded resource not supported yet' message" — closed completed, updated 23 Nov 2026, consistent with the 0.0.21 change.

### Inferences
- #33075 being closed within hours while the code is unchanged suggests it was redirected (Open WebUI commonly moves reports to Discussions) or answered with a design position rather than fixed; this is a guess — the comments were not readable.
- The maintainers' shipped direction for "tool gives the user a file" over MCP is the MCP Apps download request (v0.13.5, one month after #33075), not rendering resource links or blobs as chat attachments.

### Gaps
- Maintainers' stated positions (comments on #33075, #32041, mcpo #134/#206) could not be read in this session; GitHub Discussions were not searchable at all. A reader with normal GitHub access should open #33075 first.
- Only search-API title/body matches were examined; an issue using different wording could have been missed.

## 8. What the docs recommend for tools that must return a file to the user

### Takeaway
The docs have no recipe for "an MCP tool returns a file". The documented file-producing mechanisms are for native (workspace Python) tools: `files` events carrying Open WebUI file objects, Rich UI embeds, and the `execute` event that runs browser JS (explicitly suggested for triggering downloads). The docs state the UI event system is "only available for native Python tools"; for MCP the only documented download path is MCP Apps.

### Cited Findings
- "(Note: This refers to MCP's transport-level streaming, not Open WebUI's UI event system which is only available for native Python tools)". — [mcp.mdx L68](https://github.com/open-webui/docs/blob/dfe7f3e5df09df7106bc415fad63e1180409bd11/docs/features/extensibility/mcp.mdx)
- `files` / `chat:message:files` event: "Set or overwrite message files (for uploads, output)", payload `{files: [...]}` of "Open WebUI File Objects"; short name `files` is the one persisted by the backend. — [DOCS/docs/features/extensibility/plugin/development/events.mdx L142, L261-275, L983](https://github.com/open-webui/docs/blob/dfe7f3e5df09df7106bc415fad63e1180409bd11/docs/features/extensibility/plugin/development/events.mdx)
- `execute` event: "Use `execute` for transient interactions (confirmations, custom dialogs, triggering downloads, reading page state) and Rich UI embeds for persistent visual content"; includes a blob-download example and the advice to prefer `__event_emitter__` for downloads on iOS Safari/PWA. Embeds run in a sandboxed iframe with `allow-scripts` and `allow-downloads`. — [events.mdx L377, L589-646, L706-708](https://github.com/open-webui/docs/blob/dfe7f3e5df09df7106bc415fad63e1180409bd11/docs/features/extensibility/plugin/development/events.mdx)
- External (OpenAPI/mcpo) tools "can still emit events (status updates, notifications) via Open WebUI's event REST endpoint", using the `X-OpenWebUI-Chat-Id` / `X-OpenWebUI-Message-Id` headers Open WebUI passes. — [openapi-servers/mcp.mdx L53](https://github.com/open-webui/docs/blob/dfe7f3e5df09df7106bc415fad63e1180409bd11/docs/features/extensibility/plugin/tools/openapi-servers/mcp.mdx)
- Built-in `display_file` tool: takes "a `file_id` or `/api/v1/files/<file_id>/content`" and shows the file inline in the chat. — [DOCS/docs/features/extensibility/plugin/tools/index.mdx L581](https://github.com/open-webui/docs/blob/dfe7f3e5df09df7106bc415fad63e1180409bd11/docs/features/extensibility/plugin/tools/index.mdx)
- Getting files *into* MCP tools: pass content/URL, pass an Open WebUI file ID that the server downloads from `/api/v1/files/<id>/content` with Session auth, or use a workspace Python tool. — [mcp.mdx L235-239](https://github.com/open-webui/docs/blob/dfe7f3e5df09df7106bc415fad63e1180409bd11/docs/features/extensibility/mcp.mdx)
- MCP Apps downloads (quoted in section 3). — [mcp.mdx L258-264](https://github.com/open-webui/docs/blob/dfe7f3e5df09df7106bc415fad63e1180409bd11/docs/features/extensibility/mcp.mdx)

### Inferences
- Ranking of options for delivering a ~300 KB GPX from a self-hosted MCP server to an Open WebUI user, from the evidence above:
  1. **MCP App + `resource_link` + host download request** (Open WebUI ≥ 0.13.5, stable `WEBUI_SECRET_KEY`): spec-aligned, authenticated through the existing MCP connection, nothing in model context. Needs a `ui://` app on the tool and a resource the server can serve statelessly via `resources/read`. Alternatively the app can pass an embedded resource it already holds, or an `https://` link (opened in a new tab).
  2. **`https://` signed download URL in a text block**: works on any version and via mcpo, but depends on the model echoing the link and on a browser-reachable, separately authorised HTTP endpoint.
  3. **Workspace Python tool wrapper** inside Open WebUI that calls the server, uploads to Open WebUI Files and emits a `files` event: gives a real attachment chip, but is Open WebUI-specific code outside the MCP server. The events REST endpoint route would require the MCP server to hold an Open WebUI credential (the coupling #32041 complains about) and, per docs L225-231, MCP tools are not documented to receive the chat/message id headers.
  4. **Bare `resource_link` or embedded blob without an app**: does not work — link dropped (native) or reduced to text (mcpo); blob reduced to a placeholder.
- A tool result meant to work across clients should carry both a `resource_link` (for clients and apps that honour it) and a short text block (so Open WebUI's model sees something), and should not embed the GPX as a text resource.

### Gaps
- The docs do not say whether MCP connections receive `X-OpenWebUI-Chat-Id`/`Message-Id` headers; not checked in code, so option 3's REST-event variant is unverified for native MCP.
- No official doc or maintainer statement was found that names `resource_link` at all.
