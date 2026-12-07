---
title: Environment variables
description: Every environment variable polar-flow-mcp reads, with defaults and behaviour notes.
sidebar:
  order: 2
---

polar-flow-mcp is configured entirely through environment variables (loaded
from `.env` at startup via [`godotenv`](https://github.com/joho/godotenv)).
The server is fail-closed: missing required variables cause it to refuse to
start with a descriptive error.

## Required

| Variable | Description |
|----------|-------------|
| `POLAR_EMAIL` | Email of the Polar Flow account this server will act as. |
| `POLAR_PASSWORD` | Password for that account. Held in memory only — never written to disk. |

## Optional

| Variable | Default | Description |
|----------|---------|-------------|
| `TRANSPORT` | `http` | `http` (streamable HTTP at `/mcp`) or `stdio` (MCP over stdin/stdout). |
| `COOKIE_JAR_PATH` | `./polar-cookies.json` | Path to the chmod-600 JSON file holding `FLOW_SESSION` + `remember-me`. Use an absolute path in production. |
| `BIND_ADDRESS` | `127.0.0.1` | TCP address the HTTP server binds to. Anything other than localhost emits a warning at startup. |
| `PORT` | `8080` | TCP port for the HTTP server. |
| `LOG_LEVEL` | `info` | `info` or `debug`. |
| `LOG_FILE` | *(empty — stderr)* | If set, slog output is appended to this file (chmod 0600). Useful when stderr is unavailable, e.g. when running under Claude Code's stdio transport. |

## Inbound API key (static shared secret)

Setting `MCP_API_KEY` requires every `/mcp` request to carry that exact key as
`Authorization: Bearer <key>`. It is the lightweight alternative to inbound
OAuth: no issuer, no signing key, no forward-auth proxy, no browser round-trip —
one secret on the server, the same secret in the client. The comparison is
constant-time, and the key is never logged or echoed in a response.

`MCP_API_KEY` and `OAUTH_PUBLIC_URL` are **mutually exclusive** — the server
refuses to start with both set. Pick the one that fits the deployment.

| Variable | Default | Description |
|----------|---------|-------------|
| `MCP_API_KEY` | *(unset → auth off)* | Fixed pre-shared secret required as a Bearer token on `/mcp`. Minimum 24 characters; generate one with `openssl rand -base64 32`. |

:::caution
The key is long-lived and shared by every caller: there is no per-client
identity, no expiry, and revoking means restarting with a new key. Always
serve it over TLS. Use OAuth instead when several people need access or when
connecting Claude.ai's connector UI, which expects a full OAuth flow.
:::

Claude Code, for example, connects with:

```bash
claude mcp add --transport http polar-flow https://polar.example.com/mcp \
  --header "Authorization: Bearer $MCP_API_KEY"
```

## Inbound OAuth (app-as-Authorization-Server + DCR)

Setting `OAUTH_PUBLIC_URL` turns the server into its **own** OAuth 2.1
Authorization Server. Clients self-register via Dynamic Client Registration
(RFC 7591) — nothing to pre-create — and every `/mcp` request must carry a valid
`Authorization: Bearer` access token the server itself signed (EdDSA JWT,
validated locally). Browser login on `/mcp/oauth/authorize` is delegated to a
forward-auth proxy. When neither `OAUTH_PUBLIC_URL` nor `MCP_API_KEY` is set,
`/mcp` is unauthenticated (the historical behaviour). See
[Expose the server securely](/polar-flow-mcp/guides/expose-securely/) for the full Caddy +
Authelia + Claude.ai walkthrough.

:::note
When `OAUTH_PUBLIC_URL` **is** set, the server is fail-closed:
`OAUTH_ALLOWED_EMAIL` and `OAUTH_TRUSTED_PROXIES` are mandatory.
:::

| Variable | Default | Description |
|----------|---------|-------------|
| `OAUTH_PUBLIC_URL` | *(unset → auth off)* | Public origin and OAuth issuer, e.g. `https://polar.example.com`. The MCP resource (token audience) is this URL + `/mcp`. Setting this **enables** inbound OAuth and must match the host Claude connects to. |
| `OAUTH_ALLOWED_EMAIL` | *(required if auth on)* | Comma-separated allowlist of forward-auth identities permitted to consent. Matching is case-insensitive. This is the "lock to me" control. |
| `OAUTH_TRUSTED_PROXIES` | *(required if auth on)* | Comma-separated CIDRs/IPs whose forward-auth identity header is trusted on `/authorize`. An identity header from any other peer is ignored, so this is what stops header spoofing. Scope it to your proxy/container network. |

### Optional OAuth tuning

| Variable | Default | Description |
|----------|---------|-------------|
| `OAUTH_ALLOWED_GROUPS` | *(unset)* | Comma-separated group allowlist. When set, the forward-auth groups header must also intersect this set to consent. |
| `OAUTH_ALLOWED_ORIGINS` | *(unset)* | Comma-separated `Origin` allowlist on `/mcp` (DNS-rebinding defence). Enforced only when set; requests with no `Origin` (Claude's server-to-server calls) are always allowed. |
| `OAUTH_FORWARD_AUTH_EMAIL_HEADER` | `Remote-Email` | Forward-auth header carrying the authenticated email (Authelia default). |
| `OAUTH_FORWARD_AUTH_GROUPS_HEADER` | `Remote-Groups` | Forward-auth header carrying the user's groups. |
| `OAUTH_EXTRA_REDIRECT_URIS` | *(unset)* | Comma-separated extra exact redirect URIs accepted at registration, beyond the built-in Claude callbacks and loopback. Normally empty. |
| `OAUTH_SIGNING_KEY_PATH` | `./polar-oauth-key.json` | chmod-600 JSON file holding the EdDSA signing key. Created on first start; persist it (e.g. on a named volume) so issued tokens survive restarts. |
| `OAUTH_ACCESS_TTL_MINUTES` | `60` | Access-token lifetime in minutes. |
| `OAUTH_REFRESH_TTL_HOURS` | `720` | Refresh-token lifetime in hours (default 30 days). |

## GPX export

These enable and configure the
[`export_training_session_gpx`](/polar-flow-mcp/reference/export-gpx/) tool,
which hands out a privacy-sanitised GPX file by a short-lived download link.
The feature is off unless `PRIVACY_POLICY_PATH` is set. The other three are
validated at startup even when it is not, so a typo fails early. Walkthrough:
[Export a session as a private GPX file](/polar-flow-mcp/guides/private-gpx-export/).

| Variable | Default | Description |
|----------|---------|-------------|
| `PRIVACY_POLICY_PATH` | *(unset → export off)* | Path to the [privacy policy](/polar-flow-mcp/reference/export-gpx/#policy-file) JSON file. Setting it registers the export tool and, on the HTTP transport, the `/exports/` download route. An unreadable or invalid file stops the server at startup. A file readable by group or other logs a warning (it locates your privacy zones; `chmod 600` it). |
| `EXPORT_BASE_URL` | `OAUTH_PUBLIC_URL` when that is set, else unset | Origin download links are built on, e.g. `https://polar.example.com` or an internal address such as `http://polar-flow-mcp:8080`. `http` or `https`, scheme and host (and port) only — no path, query or credentials. Used on the HTTP transport only. |
| `EXPORT_DIR` | *(unset)* | Directory each export is also written to (files mode `0600`), and the result then carries its `path`. The delivery path for the stdio transport. Created with mode `0700` when missing. Use a directory dedicated to exports: files named `session-*.gpx` in it are deleted once older than `EXPORT_TTL`. |
| `EXPORT_TTL` | `10m` | How long an export stays downloadable, as a Go duration string (`10m`, `30m`, `1h`). Range 1–60 minutes; a bare number such as `10` is rejected. |

With the export enabled but neither a download URL (HTTP transport with
`EXPORT_BASE_URL` or `OAUTH_PUBLIC_URL`) nor `EXPORT_DIR`, the tool still
exists but every call answers with an error naming the variables to set.

## Removed (no longer used)

The following env vars existed before the migration to the Polar Flow web
API. They are now ignored — you can delete them from `.env`:

`POLAR_CLIENT_ID`, `POLAR_CLIENT_SECRET`, `POLAR_REDIRECT_URL`,
`ENCRYPTION_KEY`, `ENCRYPTION_KEY_FILE`, `KEY_PROVIDER`, `DATABASE_PATH`,
`AUTH_PROXY`, `PROXY_SHARED_SECRET`, `IDENTITY_HEADER`,
`DEV_MODE`, `DEV_USER_ID`.

The OAuth flow, SQLite store, encryption layer, and reverse-proxy auth
contract no longer exist. See the [security model](/polar-flow-mcp/explanation/security-model/)
for the current design.
