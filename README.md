# polar-flow-mcp

Single-user MCP server that drives the **reverse-engineered Polar Flow web API**
(`flow.polar.com`) from any MCP client — including creating and deleting training
targets, which the official AccessLink API does not allow.

It speaks standard MCP over **stdio** and **streamable HTTP**, so it works with any
MCP-capable client or agent. The setup examples below use Claude clients
(Claude Code, Claude Desktop, Claude.ai) because those are the ones it is tested
with; other clients take the same command or URL.

[![CI](https://img.shields.io/github/actions/workflow/status/lmgarret/polar-flow-mcp/ci.yml?branch=main&label=CI)](https://github.com/lmgarret/polar-flow-mcp/actions/workflows/ci.yml)
[![License](https://img.shields.io/github/license/lmgarret/polar-flow-mcp)](LICENSE)
[![Latest Release](https://img.shields.io/github/v/release/lmgarret/polar-flow-mcp)](https://github.com/lmgarret/polar-flow-mcp/releases/latest)

> **Not the official Polar AccessLink API.** The web API is reverse-engineered
> from browser traffic. Use a test account where possible. See `internal/flow/README.md`.

📖 **Full documentation:** <https://lmgarret.github.io/polar-flow-mcp/> — tutorials,
how-to guides, reference, and explanation (built with [Astro Starlight](https://starlight.astro.build/)).

<p align="center">
  <img src="docs/src/assets/mcp-apps/session-summary.webp" alt="A training session summary rendered inline by the bundled MCP app UI" width="760">
  <img src="docs/src/assets/mcp-apps/target-detail.webp" alt="An interval training target broken into phases" width="760">
</p>

More in the [MCP app UIs](https://lmgarret.github.io/polar-flow-mcp/reference/mcp-apps/) reference.

## Quickstart

```bash
git clone https://github.com/lmgarret/polar-flow-mcp.git
cd polar-flow-mcp
cp .env.example .env
# Edit .env — set POLAR_EMAIL and POLAR_PASSWORD
go run ./cmd/polar-flow-mcp
```

The server binds its listener immediately and logs into Polar Flow lazily: on a
cold start the login runs in a background warm-up (and again on the first request
if needed), so the MCP handshake is never blocked behind the login round-trip.
The session cookies are persisted to `./polar-cookies.json` (chmod 600) and
re-used on subsequent runs. The password is held in memory only.

> If you connect over HTTP (`"type": "http"` in your MCP client config), make
> sure the server is already running and reachable at the URL before the client
> connects — start the binary or `docker run` it first. The client expects a
> live endpoint; it does not launch the process for you.

## Running with Docker

Pre-built `linux/amd64` images are published to GHCR:

| Tag | Points to |
|-----|-----------|
| `latest` | Newest tagged release (recommended) |
| `X.Y.Z`, `X.Y`, `X` | Semver ladder — pin as tightly as you like |
| `edge` | Rolling build of `main` |
| `sha-<short>` | Exact commit |

Tagged releases (`vX.Y.Z`) also get AI-summarised release notes on the
[Releases page](https://github.com/lmgarret/polar-flow-mcp/releases). Every
merge to `main` also refreshes a rolling `edge` pre-release there, listing the
commits since the last tagged release.

### HTTP transport (recommended for persistent servers)

```bash
# Put credentials in a chmod-600 file, not on the command line
echo "POLAR_EMAIL=you@example.com" | sudo tee /etc/polar-flow/secrets.env
echo "POLAR_PASSWORD=yourpassword" | sudo tee -a /etc/polar-flow/secrets.env
sudo chmod 600 /etc/polar-flow/secrets.env

docker run -d \
  -v /etc/polar-flow/secrets.env:/.env:ro \
  -e TRANSPORT=http \
  -e BIND_ADDRESS=0.0.0.0 \
  -e COOKIE_JAR_PATH=/data/cookies.json \
  -v polar-cookies:/data \
  -p 127.0.0.1:8080:8080 \
  ghcr.io/lmgarret/polar-flow-mcp:latest
```

> `BIND_ADDRESS=0.0.0.0` is required — the default `127.0.0.1` is unreachable from outside the container.

Then point your MCP client at `http://127.0.0.1:8080/mcp`.

### stdio transport (e.g. Claude Desktop / Claude Code)

Pass `docker run` as the MCP command so the client spawns the container itself:

```json
{
  "mcpServers": {
    "polar-flow-mcp": {
      "command": "docker",
      "args": [
        "run", "--rm", "-i",
        "-e", "POLAR_EMAIL=you@example.com",
        "-e", "POLAR_PASSWORD=yourpassword",
        "-e", "TRANSPORT=stdio",
        "-e", "COOKIE_JAR_PATH=/data/cookies.json",
        "-v", "polar-cookies:/data",
        "ghcr.io/lmgarret/polar-flow-mcp:latest"
      ]
    }
  }
}
```

Two things are non-negotiable for the stdio spawn, and both must be present:

- **`-i`** on `docker run` — without it the container's stdin is not attached, so
  the client's JSON-RPC messages never reach the process.
- **`TRANSPORT=stdio`** — the default is `http`, which makes the server listen on
  a port and ignore stdin entirely.

Also use `--rm` (not `--name`/`--restart`): the client spawns a fresh container
per launch, and a leftover named container makes the next launch fail with
"name already in use".

> **Symptom of getting this wrong:** the client logs `initialize` and then, ~60s
> later, `Request timed out` / `transport closed`, while the server's own logs
> show `msg="polar-flow-mcp starting" transport=http`. That mismatch — the client
> speaking stdio to an HTTP-mode server (or `docker run` missing `-i`) — means the
> handshake never arrives. Add `-i` and `TRANSPORT=stdio`. The HTTP access log
> (`msg="http: request" rpc_method=initialize`) only appears when a request
> actually reaches the HTTP listener, so its absence confirms a stdio/http mixup.

### Docker Compose (Portainer / persistent server)

Credentials are loaded from a secrets file bind-mounted into the container so
they never appear in `docker inspect`, Portainer's UI, or the environment block.

**1. Create the secrets file on the host (once):**

```bash
sudo mkdir -p /etc/polar-flow
sudo tee /etc/polar-flow/secrets.env <<'EOF'
POLAR_EMAIL=you@example.com
POLAR_PASSWORD=yourpassword
EOF
sudo chmod 600 /etc/polar-flow/secrets.env
```

**2. Deploy with the bundled `docker-compose.yml`:**

```yaml
services:
  polar-flow-mcp:
    image: ghcr.io/lmgarret/polar-flow-mcp:latest
    volumes:
      - /etc/polar-flow/secrets.env:/.env:ro   # secrets, never in env block
      - polar-data:/data
    environment:
      COOKIE_JAR_PATH: /data/polar-cookies.json
      TRANSPORT: http
      BIND_ADDRESS: "0.0.0.0"
    ports:
      - "127.0.0.1:8080:8080"
    restart: unless-stopped

volumes:
  polar-data:
```

The server reads `/.env` on startup via `godotenv` — credentials are in memory only and never written to disk by the server itself.

## Tools

| Tool | Description |
|------|-------------|
| `get_user_info` | Linked Polar account identity + profile basics |
| `list_sports` | Full Polar sport-id → name catalogue (the `sport_id` values for targets/sessions) |
| `get_training_zones` | Heart-rate / speed (pace) / power zones 1–5 of a sport in bpm, km/h (min/km) and W — what the zone numbers on targets mean |
| `create_sport_profile` | Create a sport's profile with Polar's default zones (idempotent) |
| `update_training_zones` | Set a sport's HR / speed / power zones by hand, or reset them to Polar's defaults |
| `delete_sport_profile` | Delete a sport's profile (confirms first; Polar keeps the last one) |
| `create_training_target` | Schedule a target: no goal, one volume metric (time / distance / kcal), a race pace, or phases (nested repeats, zone ranges, manual advance); multi-sport via `exercises` |
| `list_training_targets` | Targets in a date range |
| `delete_training_target` | Delete a target by ID |
| `get_training_target` | Read one target by ID |
| `update_training_target` | Full-replace edit of one target by ID (multi-sport: all sports in `exercises`; Polar can't add or remove one) |
| `get_calendar_events` | Raw calendar events in a date range |
| `get_calendar_week_summary` | Per-ISO-week totals strip (≤45-day range) |
| `list_training_sessions` | Completed sessions in a date range |
| `get_training_session_summary` | Summary view of one session |
| `get_training_session_details` | Compact detail of one session: totals, time in HR / speed / power zones, per-rep splits of a planned target (pace, HR, power), laps, hills |
| `get_training_session_samples` | A session's HR / speed / pace / power / cadence / altitude curves, averaged into fixed buckets; one rep or a time window at a time |
| `get_training_session_track` | A session's GPS track (fixes with their offset from the start), evenly down-sampled |
| `export_training_session_gpx` | Export a session as a privacy-sanitised GPX file (privacy zones cut, sensors stripped per a server-side policy), fetched by a short-lived download link — only when `PRIVACY_POLICY_PATH` is set |
| `get_progress_summary` | Aggregated training totals over a range |
| `get_daily_activity` | 24/7 activity per day: steps, active time, calories, intensity bands, day/night HR; intraday curves for one day |
| `get_sleep` | Recorded nights: sleep times, duration, Sleep Score, continuity, stages and hypnogram |
| `create_training_session` | Log a manually-entered completed session (writes real data — coach must only call on explicit user request) |
| `edit_training_session` | Edit a completed session: note, feeling (1–5), and — on manual sessions — name, sport, duration, distance, HR, kcal, speed |
| `delete_training_session` | Delete a completed session by ID |
| `list_favorites` | Favorites (workout templates) and imported routes |
| `get_favorite` | Read one favorite by ID |
| `create_favorite` | Create a favorite (duration, distance, kcal, race-pace or phased goal — same goal rules as targets, single sport) |
| `update_favorite` | Full-replace edit of one favorite |
| `rename_favorite` | Rename a favorite or route |
| `set_favorite_sport` | Change a favorite's or route's sport (validated and verified) |
| `delete_favorite` | Delete a favorite or route |
| `save_target_as_favorite` | Save a scheduled target as a new favorite |
| `schedule_favorite` | Put a favorite in the diary as a training target on a date |
| `import_route` | Import a GPX/TCX file (parsed server-side) as a route favorite |
| `get_route` | Read a route's geometry (down-sampled waypoints) |

`create_training_session`, `delete_training_target`, `delete_training_session`
and `delete_favorite` ask the user to confirm before they run, on hosts that
support MCP elicitation. Where the client cannot
be asked, the call proceeds unconfirmed — see
[User confirmation on writes](https://lmgarret.github.io/polar-flow-mcp/reference/mcp-tools/#user-confirmation-on-writes).

## Claude skill

The `polar-flow` skill (`skill/polar-flow/`) teaches Claude how to use these
tools together — which one fits, full-replace edits, safe writes. Install it
from the plugin marketplace in this repo (Claude Code):

```
/plugin marketplace add lmgarret/polar-flow-mcp
/plugin install polar-flow@polar-flow-mcp
```

or download `polar-flow.skill` from a [release](https://github.com/lmgarret/polar-flow-mcp/releases/latest)
and upload it in Claude.ai. See
[Install the polar-flow skill](https://lmgarret.github.io/polar-flow-mcp/guides/install-the-skill/).

## Configuration

See [`.env.example`](.env.example). Required:

- `POLAR_EMAIL`, `POLAR_PASSWORD` — credentials for the Polar Flow account

Optional:

- `COOKIE_JAR_PATH` — where to persist session cookies (default `./polar-cookies.json`)
- `TRANSPORT` — `stdio` or `http` (default `http`)
- `BIND_ADDRESS`, `PORT` — HTTP listen address
- `LOG_LEVEL`, `LOG_FILE`
- `MCP_API_KEY` — enable inbound auth with a fixed pre-shared key (see below)
- `OAUTH_PUBLIC_URL` (+ `OAUTH_ALLOWED_EMAIL`, `OAUTH_TRUSTED_PROXIES`) — enable inbound OAuth (see below)

GPX export (see [Export a session as a private GPX file](https://lmgarret.github.io/polar-flow-mcp/guides/private-gpx-export/)):

| Variable | Default | Range / format |
|----------|---------|----------------|
| `PRIVACY_POLICY_PATH` | unset — export off | Path to the privacy policy JSON; setting it registers `export_training_session_gpx`. An invalid file stops startup. |
| `EXPORT_BASE_URL` | `OAUTH_PUBLIC_URL` if set | `http(s)://host[:port]`, no path; origin of the download links (HTTP transport only). May be an internal Docker address. |
| `EXPORT_DIR` | unset | Directory each export is also written to (created `0700`); `session-*.gpx` files in it are deleted after `EXPORT_TTL`. |
| `EXPORT_TTL` | `10m` | Go duration, 1–60 minutes. |

## Exposing to the internet (Claude.ai)

By default the HTTP transport has **no inbound auth** — run it on localhost or a
trusted network. Two mutually-exclusive mechanisms secure a public deployment.

### Static API key (simplest)

Set `MCP_API_KEY` to a secret of at least 24 characters (`openssl rand -base64 32`)
and every `/mcp` request must carry it as `Authorization: Bearer <key>`. Nothing
else to run — no issuer, no signing key, no forward-auth proxy. Works with
Claude Code:

```bash
claude mcp add --transport http polar-flow https://polar.example.com/mcp \
  --header "Authorization: Bearer $MCP_API_KEY"
```

The trade-off: one long-lived secret shared by every caller, no per-client
identity, and revoking it means restarting with a new key. Serve it over TLS.
Claude.ai's connector UI expects a full OAuth flow, so use OAuth for that.

### OAuth 2.1 (Claude.ai connectors)

Set `OAUTH_PUBLIC_URL` to turn the server into its **own OAuth 2.1
Authorization Server**: clients self-register via Dynamic Client Registration
(nothing to paste), browser login on the consent step is delegated to a
forward-auth proxy (Authelia), and an email allowlist decides who may connect.
Access tokens are short-lived EdDSA JWTs the server signs and validates itself —
no database. Because it provides DCR, **Claude Code (CLI) works over the same
public URL**.

See **[Expose the server securely (Caddy + Authelia + Claude.ai)](https://lmgarret.github.io/polar-flow-mcp/guides/expose-securely/)**
for the complete walkthrough — including why forward-auth goes on `/authorize`
only and which hardening env vars to set.

## Multi-user

This server is single-user by design: it acts as exactly one Polar account.
To serve more than one account, run multiple instances (e.g. one container per
user). The previous OAuth / proxy-auth machinery was removed because the Polar
Flow web API requires email/password and per-user credential storage is a
materially heavier risk profile than per-user OAuth tokens.

## How it works

`internal/flow/` wraps an [ogen](https://github.com/ogen-go/ogen)-generated
Go client against a vendored copy of the OpenAPI spec from the sibling
[polar-openapi-maker](https://github.com/lmgarret/polar-openapi-maker) repo.
The wrapper:

- Performs Polar's internal OAuth login chain headlessly (see `internal/flow/login.go`).
- Persists `FLOW_SESSION` + `remember-me` to a chmod-600 cookie jar.
- Injects `X-Requested-With: XMLHttpRequest` on every `/api/*` mutation
  (Play's CSRF filter requires it).
- Detects `401 {"error":"NotAuthenticated"}` and runs a 3-hop silent refresh
  before retrying the request once.

## Disclaimer

This project is not affiliated with, endorsed by, or sponsored by Polar Electro Oy. "Polar" and "Polar Flow" are trademarks of their respective owner.

This software drives an unofficial, reverse-engineered web API that is not publicly documented, may change or break without notice, and whose use may be contrary to Polar's Terms of Service. **Use at your own risk.** The author accepts no responsibility for account suspension or any other consequences arising from its use. Use a dedicated test account where possible.

## License

MIT — see [LICENSE](LICENSE).
