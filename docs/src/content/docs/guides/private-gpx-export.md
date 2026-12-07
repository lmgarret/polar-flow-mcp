---
title: Export a session as a private GPX file
description: Write a privacy policy, turn on the GPX export, and let Claude Code or Open WebUI with Open Terminal fetch a sanitised file of your run — without your home or work location in it.
sidebar:
  order: 3
---

Uploading a run to Strava or a club site normally hands over everything your
watch recorded: where you started (often your front door), your heart rate,
the time you left home. Strava's own privacy zones only hide that from *other
users*; Strava itself still receives it.

This guide sets up the `export_training_session_gpx` tool, which produces a GPX
file that has already been cleaned **before** it leaves the server. You
describe your private places once, in a file on the server; Claude then exports
sessions against it and fetches the result with a shell command. What the
cleaning does and does not protect is explained in
[Track privacy](/polar-flow-mcp/explanation/track-privacy/); every option is
listed in the [GPX export reference](/polar-flow-mcp/reference/export-gpx/).

The server does not upload anywhere. It produces the file; the agent (or you)
takes it from there.

## 1. Write a policy file

The policy says which places to cut out and which sensor data to keep. Start
from this, replacing the coordinates with your own:

```json
{
  "salt": "PASTE-THE-OUTPUT-OF-openssl-rand-base64-32-HERE",
  "zones": [
    { "name": "zone-a", "around": { "lat": 45.0, "lon": 7.0 }, "radius_m": 600 },
    { "name": "zone-b", "around": { "lat": 45.1, "lon": 7.1 }, "radius_m": 400 }
  ]
}
```

- **`around` + `radius_m`** marks a place to hide. The server does not cut a
  circle centred on it — that would point straight at your address. It draws
  an irregular shape that contains the place, is off-centre from it, and is
  always the same shape for the same file. `radius_m` is 50 to 20000 metres;
  pick it so the area holds many plausible homes, not just yours (a few hundred
  metres in a town, more in the countryside).
- **`salt`** is what makes that shape unpredictable. Generate it once with
  `openssl rand -base64 32` and **never change it**: a new salt draws a new
  shape, and two different shapes around the same place narrow it down.
- **`name`** appears in the export report (`zones_hit`) that is shown in chat,
  so use a neutral label such as `zone-a`, not a street name.

With nothing else set, the export keeps elevation and strips heart rate,
cadence and power. To keep more, add for example `"keep": ["elevation", "hr"]`.
Other options — closing loops, shifting the start time — are in the
[policy reference](/polar-flow-mcp/reference/export-gpx/#policy-file).

Save the file somewhere only the server reads, and lock it down — it is a map
of the places you want hidden:

```bash
sudo mkdir -p /etc/polar-flow
sudo $EDITOR /etc/polar-flow/privacy-policy.json
sudo chmod 600 /etc/polar-flow/privacy-policy.json
```

The server logs a warning at startup if the file is readable by group or
other. If the file has a mistake, the server refuses to start and names the
field, for example `policy: zones[0].radius_m: must be within 50–20000`.

## 2. Turn the export on

Point `PRIVACY_POLICY_PATH` at the file and tell the server where downloads
will be fetched from. With the bundled Docker Compose setup:

```yaml
services:
  polar-flow-mcp:
    image: ghcr.io/lmgarret/polar-flow-mcp:latest
    volumes:
      - /etc/polar-flow/secrets.env:/.env:ro
      - /etc/polar-flow/privacy-policy.json:/privacy-policy.json:ro
      - polar-data:/data
    environment:
      COOKIE_JAR_PATH: /data/polar-cookies.json
      TRANSPORT: http
      BIND_ADDRESS: "0.0.0.0"
      PRIVACY_POLICY_PATH: /privacy-policy.json
      EXPORT_BASE_URL: https://polar.example.com   # where your agent's shell reaches the server
      EXPORT_TTL: 10m                              # optional; 1m–60m, default 10m
```

`EXPORT_BASE_URL` is a scheme and host only (`https://polar.example.com`, or
`http://polar-flow-mcp:8080`), with no path. If you already set
`OAUTH_PUBLIC_URL`, you can leave `EXPORT_BASE_URL` out and the public URL is
used.

Restart, and look for this line in the logs:

```text
level=INFO msg="GPX export enabled" zones=2 base_url=https://polar.example.com export_dir="" ttl=10m0s
```

If it is missing, `PRIVACY_POLICY_PATH` is not set and the tool does not exist.

## 3. Export from Claude Code

Claude Code has a shell, so it can download the file itself.

> "Export Sunday's long run as a GPX I can upload to Strava."

Claude finds the session with `list_training_sessions`, then calls:

```json
export_training_session_gpx {"session_id": 9000000001}
```

The result reports what was removed (points, metres trimmed at each end, zones
hit, sensors stripped) and contains a ready-made command, which Claude runs:

```bash
curl -fsSLo session-9000000001.gpx 'https://polar.example.com/exports/<id>/session-9000000001.gpx'
```

The link needs no credentials, works as many times as needed, and stops working
after `EXPORT_TTL` (10 minutes by default). The file never passes through the
chat itself.

### Running over stdio instead

On the stdio transport there is no download link. Set `EXPORT_DIR` instead,
and each export is written there; the result gives its `path`, which Claude
reads directly:

```bash
PRIVACY_POLICY_PATH=/etc/polar-flow/privacy-policy.json
EXPORT_DIR=/home/you/polar-exports
```

Use a directory that holds nothing else: files named `session-*.gpx` in it are
deleted once they are older than `EXPORT_TTL`. A missing directory is created
with mode `0700`, and files are written with mode `0600`, so they are readable
only by the user the server runs as. If the server runs in a container, the
`path` it reports is the path inside the container, and the files belong to the
container's user.

## 4. Export from Open WebUI with Open Terminal

In Open WebUI the model talks to polar-flow-mcp over HTTP, and Open Terminal
gives it a shell in a separate container. That shell only has to reach the
server, not the internet, so `EXPORT_BASE_URL` can be an **internal Docker
address**. Put both containers on the same Docker network and use the
server's service name:

```yaml
    environment:
      PRIVACY_POLICY_PATH: /privacy-policy.json
      EXPORT_BASE_URL: http://polar-flow-mcp:8080
```

Then ask as before. The model calls the tool and runs the `curl -fsSLo …`
command from the result in its terminal; the file lands in the terminal's
working directory.

A link built on an internal address only works from inside that Docker
network. If you also want to click links from your own browser, use an address
your browser can reach instead.

## Behind a reverse proxy

The download route `/exports/…` is deliberately **not** protected by
`MCP_API_KEY` or OAuth: a shell running `curl` has no way to sign in, and the
long random id in the link is what guards the file. Your proxy has to let it
through untouched:

- Pass `/exports/` to the server **without a sign-in page**. If your proxy puts
  forward-auth (Authelia, oauth2-proxy, …) in front of everything, exclude
  `/exports/`; `curl` would otherwise save the login page as your GPX. The
  Caddy setup in [Expose the server securely](/polar-flow-mcp/guides/expose-securely/)
  forward-auths only `/mcp/oauth/authorize`, so it already does this.
- Do not cache it. The server answers with `Cache-Control: no-store`.
- Keep it out of the proxy's own access log if you can: the server redacts the
  id from its log, but the proxy sees the full link.

An unknown, expired or mistyped link gets a plain `404`.

## When an export fails

| Message | What to do |
|---------|------------|
| `no delivery path configured: set EXPORT_BASE_URL (HTTP transport) or EXPORT_DIR` | Set one of them and restart. |
| `nothing left outside the privacy zones` | The whole activity happened inside your zones; there is nothing safe to share. |
| `Session … has no GPS track …` | Manually entered sessions and indoor sports have no track. |
| `this session has no UTC offset, so its times cannot be exported` | Polar did not say which time zone the session was recorded in, so its times cannot be written correctly. |
