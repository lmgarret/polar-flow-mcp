---
title: Track privacy
description: What the privacy-sanitised GPX export removes, how privacy zones are drawn and loops are closed, and the limits it accepts.
sidebar:
  order: 4
---

A GPS track says more than where you ran. Its first and last points usually
sit on your doorstep, the same few streets show up in every activity, and the
start times describe your week. Platforms such as Strava offer privacy zones,
but those only hide the points from *other people*: the platform still
receives and stores the full track.

The [`export_training_session_gpx`](/polar-flow-mcp/reference/export-gpx/) tool
takes the other approach. The file is cleaned on your own server, against a
policy only the server can read, so the sensitive parts never reach the
destination at all. This page explains what that cleaning does and where it
stops. To set it up, see
[Export a session as a private GPX file](/polar-flow-mcp/guides/private-gpx-export/).

## What leaves the server

Starting from the session as the watch recorded it, at full resolution:

1. **Every point inside a privacy zone is removed** — at the start, at the end,
   and wherever the activity passes through a zone in the middle. No point is
   added at the zone's edge to replace them.
2. **Lines through a zone are broken.** When the track jumps over a zone
   between two points that are both outside it (a pause, a GPS dropout), both
   points stay, but the file starts a new track segment at the second one, so
   no line is drawn across the zone.
3. **A loop that starts and ends in the same zone is closed** where the way out
   and the way back meet (below), or left as a plain trim when they don't.
4. **Sensor data is stripped** unless the policy keeps it. By default only
   elevation is kept; heart rate, cadence and power are removed. The policy
   lists what to *keep*, so anything it does not name is removed.
5. **Times can be blurred.** With `start_rounding_min` set, every time is
   shifted back by the same amount so the activity starts on a round multiple
   of that many minutes. Pauses and gaps keep their real length.
6. **Nothing else is written**: no device, no author, no activity name, no
   bounds. Only positions, times, the kept sensors and a sport category.

Every point in the file is a point the watch recorded: its position is
unchanged, and its time moves only by that one uniform shift. If fewer than
two points survive, the export fails instead of producing an empty or
near-empty file.

The zone coordinates themselves never leave the server either: they are not
tool arguments, not in the tool result, and not in log lines — even the
policy's error messages name the bad field without quoting its value. The
result reports *how much* was removed and *which* zones (by name) were hit,
never *where*.

## How a zone is drawn

A circle centred on your address is easy to undo: collect a few cut points
from several exports, fit a circle through them, and its centre is your front
door. So for a zone given as `around` + `radius_m`, the server instead draws an
irregular polygon with these properties, all of them checked on the finished
shape:

- **8 to 12 corners**, and the outline never crosses itself.
- **Your place is well inside it**: at least 0.3 × the radius from every edge.
  With a 500 m radius, that is at least 150 m from the nearest edge.
- **It is not centred on your place.** The shape's centre (its area centroid)
  is at least 0.25 × the radius away — 125 m or more for a 500 m radius — in a
  direction that depends on the salt.
- **Its size is close to what you asked for**: every corner is between 0.8 and
  1.25 × the radius from that centre (400–625 m for 500 m).

The shape is computed from four things only: the salt, the zone's name, the
point and the radius. There is no clock and no randomness from outside, so the
same policy file always gives exactly the same shape and every export cuts at
the same edges. That stability matters: if each export drew a fresh shape,
overlaying a handful of them would narrow your location down to where they all
overlap. It is also why the salt must never change.

The server draws candidate shapes from the salt and keeps the first that passes
every check above. If none passes, the policy fails to load and the server does
not start — it never falls back to an unchecked shape.

An `around` zone must lie within 85° of the equator and keep its point at
least 2.5 × the radius from the ±180° meridian (that is as far as any corner of
a passing shape can reach). The shapes are built on a flat latitude/longitude
grid that does not wrap, so a zone outside those bounds would be drawn
partly off the map and fail to cover ground it should; instead the policy
fails to load.

A zone given as `polygon` is used exactly as written; the checks above apply
only to derived zones. Its corners must be listed in order around the zone: a
polygon whose edges cross is rejected, because the parts where the outline
folds over itself would count as outside. It must also not cross the ±180°
meridian: the server would read it as wrapping the long way round, covering
nearly the whole band of latitudes, and cut far too much rather than too
little.

## How a loop is closed

Most runs start and end at home. Cutting the zone from both ends of such a run
leaves two loose ends at the zone's edge — often on different streets — that
together still point inwards. The export tries to join them using only what was
actually recorded.

It looks along the first stretch of track after the cut and the last stretch
before the cut (each at most `max_extra_trim_m` long, 1000 m by default) for a
pair of recorded points no more than `join_tolerance_m` apart (15 m by
default). Typically that is the same street, passed once on the way out and
again on the way back. Of all such pairs it picks the one that throws away the
least track, and drops everything before the first point and after the second.
The file then starts and ends at two real points a few metres apart, out on a
shared street, with no line drawn between them and nothing invented.

If the two legs never come that close — you left by one road and came back by
another — the loop stays open: both ends are simply trimmed at the zone, and
the report says `loop_closed: false`. Loop closing is only attempted when the
first and last recorded points are in the **same** zone, and it can be turned
off with `"close_loop": false`.

## Getting the times right

Polar stores a session's start as local wall-clock time. A GPX file needs UTC,
and a wrong offset would shift the whole activity by hours on the destination
platform. The export therefore takes the offset Polar records for the exercise
itself, and refuses to export a session that does not carry one rather than
guess.

## Accepted limits

The export removes what it can without inventing data. These limits are known
and accepted:

- **One-way activities are trimmed at one end only and not closed.** A run
  from home to work, with only home in a zone, ends exactly where you left the
  track — at your office if that has no zone of its own.
- **After many exports the zone's outline becomes inferable from the cut
  points.** Each export reveals a few places on the edge of the shape. The zone
  must therefore be large enough to contain many plausible addresses, so that
  knowing its outline does not tell anyone which one is yours.
- **The recurring cut point shows which street leads toward the zone.** If
  every run leaves along the same road, every file starts on that road.
- **Passes through a zone in the middle of an activity split the track into
  segments.** The gap is visible on the map and in `interior_cuts`; the file
  does not bridge it.
- **Zones near the poles or across the ±180° meridian are not supported.**
  Zone shapes are treated as flat on a latitude/longitude grid, which is
  accurate for zones a few kilometres across. An `around` zone beyond 85°
  latitude or reaching the meridian makes the policy fail to load.
- **What the destination does with the file is your concern.** That includes
  its terms of use: Strava's API terms reportedly restrict third-party
  MCP/AI use. This was not verified from the terms themselves.

## The download link

The file is handed out by a link with a long random id (256 bits). Anyone who
has the link can fetch the file until it expires (10 minutes by default), with
no sign-in — which is exactly what lets an agent's shell download it with
`curl`. The id is never written to the server's log, and an unknown, expired or
mistyped link gets the same `404`. Exports live in memory only and disappear on
restart. See the [download route](/polar-flow-mcp/reference/export-gpx/#download-route)
for the details.
