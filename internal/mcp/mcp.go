// Package mcp registers Polar Flow MCP tools against a shared *flow.Client.
//
// Single-user mode: the server acts as the single Polar account configured in
// POLAR_EMAIL / POLAR_PASSWORD. The proxy-identity layer that lived here
// previously (when the project wrapped the official AccessLink OAuth API) is
// gone. To serve multiple accounts, run one instance per account.
package mcp

import (
	"context"
	"encoding/json"
	"log/slog"
	"strconv"
	"time"

	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/lmgarret/polar-flow-mcp/internal/convert"
	"github.com/lmgarret/polar-flow-mcp/internal/flow"
)

// sensitiveArgKeys holds arg names whose values must not appear in logs.
var sensitiveArgKeys = map[string]bool{
	"name": true, "note": true, "description": true, "phases": true,
	// Route files: large, and a GPS trace reveals where the user trains.
	"content": true,
}

func safeArgs(args map[string]any) map[string]any {
	if len(args) == 0 {
		return nil
	}
	out := make(map[string]any, len(args))
	for k, v := range args {
		if sensitiveArgKeys[k] {
			out[k] = "[redacted]"
		} else {
			out[k] = v
		}
	}
	return out
}

func withLogging(name string, h func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error)) func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	return func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		start := time.Now()
		slog.Info("tool: call", "tool", name, "args", safeArgs(req.GetArguments()))
		result, err := h(ctx, req)
		ms := time.Since(start).Milliseconds()
		switch {
		case err != nil:
			slog.Warn("tool: error", "tool", name, "duration_ms", ms, "error", err)
		case result != nil && result.IsError:
			msg := ""
			if len(result.Content) > 0 {
				if t, ok := result.Content[0].(mcpgo.TextContent); ok {
					msg = t.Text
				}
			}
			slog.Warn("tool: tool_error", "tool", name, "duration_ms", ms, "error", msg)
		default:
			slog.Info("tool: done", "tool", name, "duration_ms", ms)
			ensureStructured(result)
		}
		return result, err
	}
}

// ensureStructured gives a successful plain-text result (e.g. "No favorite
// with favorite_id 7.", "Cancelled: …") a structured payload. UI-bound tools
// advertise an outputSchema, and the MCP spec then requires structuredContent
// on every non-error result — the TypeScript SDK client rejects the call with
// "has an output schema but did not return structured content" otherwise.
// Input requests (the confirmation leg) carry no content and are left alone.
func ensureStructured(result *mcpgo.CallToolResult) {
	if result == nil || result.StructuredContent != nil || result.ResultType == mcpgo.ResultTypeInputRequired {
		return
	}
	msg := ""
	for _, c := range result.Content {
		if t, ok := c.(mcpgo.TextContent); ok {
			msg = t.Text
			break
		}
	}
	result.StructuredContent = noticePayload("notice", msg)
}

// noticePayload is the widget payload for a result with no data to show. The
// MCP-app UIs render it as a notice card; kind is "notice" (a plain statement
// such as "No target with id 7.") or "cancelled" (the user declined a
// confirmation). Tool errors need no payload — the UIs render isError results
// as an "error" notice from their text.
func noticePayload(kind, message string) map[string]any {
	return map[string]any{"type": "notice", "kind": kind, "message": message}
}

func uiMeta(resourceURI string) *mcpgo.Meta {
	return mcpgo.NewMetaFromMap(map[string]any{
		"ui": map[string]any{"resourceUri": resourceURI},
	})
}

// widgetOutputSchema is a permissive object schema advertised by every
// UI-bound tool. Declaring an outputSchema is what makes the host (Claude
// Desktop) forward a result's structuredContent to the MCP-app iframe: without
// one, the host drops structuredContent from the ui/notifications/tool-result
// it delivers, and the app hangs on "Loading…" with no data. It is deliberately
// permissive ({"type":"object"}) — we do not enable server-side output
// validation (WithOutputSchemaValidation), so this only advertises "returns an
// object" and never rejects a payload.
var widgetOutputSchema = json.RawMessage(`{"type":"object"}`)

// bindUI links a tool to its MCP-app UI resource and advertises structured
// output so the host delivers the result's structuredContent to that UI.
func bindUI(t *mcpgo.Tool, resourceURI string) {
	t.Meta = uiMeta(resourceURI)
	t.RawOutputSchema = widgetOutputSchema
}

// Delivering data to the MCP-app UIs: current hosts (Claude Desktop, tested
// 2026-07) drop the result's structuredContent from the ui/notifications/tool-
// result they forward to the iframe, even when the tool advertises an
// outputSchema — so a text content block is the only channel the app can read.
// The helpers below always set StructuredContent (correct per spec; preferred by
// hosts that honour it) AND expose the same tagged payload as text. Every widget
// payload is a map with a "type" discriminator; the UIs parse the first text
// block that is a JSON object carrying that "type" field. See internal/mcp/ui/.

// widgetResult marshals the payload to the sole text block and mirrors it into
// StructuredContent. Use for read tools whose payload already is the full data.
func widgetResult(payload map[string]any) *mcpgo.CallToolResult {
	b, _ := json.MarshalIndent(payload, "", "  ")
	result := mcpgo.NewToolResultText(string(b))
	result.StructuredContent = payload
	return result
}

// widgetResultText keeps a human-readable summary as the primary text block (for
// the model) and appends the tagged payload as a second, machine-readable block
// (for the UI). Use for confirmation / list tools whose sentence carries meaning.
func widgetResultText(modelText string, payload map[string]any) *mcpgo.CallToolResult {
	result := mcpgo.NewToolResultText(modelText)
	result.StructuredContent = payload
	if b, err := json.Marshal(payload); err == nil {
		result.Content = append(result.Content, mcpgo.NewTextContent(string(b)))
	}
	return result
}

// RegisterTools registers all Polar Flow MCP tools with the given server.
//
// Documentation convention (read before adding or editing a tool):
// the vendored OpenAPI spec, internal/flow/openapi.yaml, is the source of truth
// for endpoint behaviour, units, quirks, and worked request examples — and ogen
// mirrors every schema `description` as a Go doc comment in
// internal/flow/gen/oas_schemas_gen.go. When writing a tool or parameter
// description here, lift the relevant detail from those (units, conventions,
// edge cases) and translate it to this layer's simplified, user-facing
// parameters (e.g. flat phases, metres, seconds, intensity labels) rather than
// the raw wire fields. Aim for descriptions rich enough that a caller never has
// to read the spec: state units explicitly, and give a concrete worked example
// in the tool description for any tool with non-trivial inputs.
func RegisterTools(s *server.MCPServer, fc *flow.Client) {
	t := mcpgo.NewTool("get_user_info",
		mcpgo.WithDescription(
			"Return identity, country, and basic profile info for the linked Polar Flow "+
				"account. Returns the account's numeric user id (used internally to scope "+
				"session queries), email, first/last name, and country, plus the physical "+
				"heart-rate thresholds under \"thresholds\": \"aerobic_bpm\" and "+
				"\"anaerobic_bpm\" (bpm). Stored Polar Flow physical settings win; a null "+
				"stored threshold is estimated as 75% (aerobic) / 90% (anaerobic) of "+
				"maximum heart rate, rounded to whole bpm, and stays null when HRmax is "+
				"unset or non-positive. Read-only; takes no arguments. Good first call to "+
				"confirm which account the server is driving.",
		),
	)
	bindUI(&t, "ui://polar-flow/user.html")
	s.AddTool(t, withLogging("get_user_info", GetUserInfoHandler(fc)))

	s.AddTool(mcpgo.NewTool("list_sports",
		mcpgo.WithDescription(
			"Return the full Polar sport catalogue as a map of numeric sport id to its "+
				"name constant (e.g. \"1\": \"RUNNING\", \"2\": \"CYCLING\", \"23\": \"SWIMMING\"). "+
				"These ids are the sport_id values accepted by create_training_target and "+
				"create_training_session. Call this to discover the id for any non-running "+
				"sport before creating a workout. Takes no arguments. The catalogue is a "+
				"moving snapshot — Polar adds sports over time, so re-fetch rather than "+
				"hard-coding ids.",
		),
	), withLogging("list_sports", ListSportsHandler(fc)))

	tz := mcpgo.NewTool("get_training_zones",
		mcpgo.WithDescription(
			"Return the athlete's heart-rate, speed/pace and power training zones — what "+
				"hr_zone / speed_zone / power_zone 1–5 mean in bpm, km/h (with min/km pace) and "+
				"watts. Use it before planning a zoned workout (create_training_target, "+
				"create_favorite) to pick zone numbers from a target pace / wattage / heart rate, "+
				"or to explain a zone to the user.\n\n"+
				"Zones are per sport: pass sport_id for the sport you are planning. If the account "+
				"has a stored sport profile for it, its zones are returned (source \"profile\"; "+
				"setting \"free\" = limits typed in by the user). Otherwise Polar's defaults for "+
				"that sport are computed without saving anything (source \"default\"). Without "+
				"sport_id, every stored sport profile is returned (possibly none).\n\n"+
				"Each zone is the half-open range [min, max); zones are contiguous. The top speed "+
				"and power zones are open-ended (max_kmh / max_w null). A zone type the sport does "+
				"not support is omitted (swimming and strength have heart-rate zones only). "+
				"Defaults: heart rate = 50/60/70/80/90/100 % of max HR; running speed and power = "+
				"55/70/85/100/115 % of MAS / MAP; cycling power = 55/75/90/105/120 % of FTP; "+
				"cycling speed = fixed 10/20/30/40/50 km/h. thresholds lists MAS (km/h), MAP and "+
				"FTP (W) where they apply, with \"estimated\" when Polar derived them from the "+
				"user's physical info rather than a test.\n\n"+
				"Example: sport_id 1 → heart_rate.zones[3] = {zone: 4, min_bpm: 152, max_bpm: 171}, "+
				"so a run at 160 bpm is hr_zone 4.",
		),
		mcpgo.WithInteger("sport_id", mcpgo.Min(1),
			mcpgo.Description("Polar sport id (1 = running, 2 = cycling, 23 = swimming; "+
				"list_sports has them all). Omit to list every stored sport profile.")),
	)
	bindUI(&tz, zonesUI)
	s.AddTool(tz, withLogging("get_training_zones", GetTrainingZonesHandler(fc)))

	ct := mcpgo.NewTool("create_training_target",
		mcpgo.WithDescription(
			"Create a scheduled Polar Flow training target (a planned workout in the diary). "+
				"Returns the new target's numeric id.\n\n"+
				targetGoalDoc+"\n\n"+
				"Units: distances are METRES (the Flow UI shows km — 5 km = 5000), durations "+
				"are SECONDS. Intensity is a Polar zone 1–5 on one of three metrics: heart "+
				"rate (intensity.hr_zone, or an effort label: easy→1–2, aerobic→2, tempo→3, "+
				"threshold→4, vo2max→5), power (intensity.power_zone; needs a power-capable "+
				"sport such as cycling), or speed/pace (intensity.speed_zone). All three are "+
				"zone INDICES, not raw bpm/watts/km-h values — call get_training_zones with the "+
				"sport_id to see what each zone means for this athlete.\n\n"+
				"Example A — 35-minute easy run (VOLUME):\n"+
				"  name: \"Easy 35 min\", date: \"2026-06-14\", duration_s: 2100, sport_id: 1\n\n"+
				"Example B — 10 min warmup, 5×1 km @ threshold with 2 min jog recovery, 10 min cooldown:\n"+
				"  name: \"5x1km Threshold\", date: \"2026-06-02\", time: \"09:00\", sport_id: 1,\n"+
				"  phases: [\n"+
				"    {\"type\": \"warmup\", \"duration_s\": 600},\n"+
				"    {\"type\": \"repeat\", \"reps\": 5, \"name\": \"1km rep\", \"goal\": {\"distance_m\": 1000}, "+
				"\"intensity\": {\"label\": \"threshold\"}, \"recovery\": {\"duration_s\": 120}},\n"+
				"    {\"type\": \"cooldown\", \"duration_s\": 600}\n"+
				"  ]\n"+
				"Example C — half-marathon paced by km blocks (each block its own HR zone range):\n"+
				"  name: \"Half marathon\", date: \"2026-10-25\", time: \"09:00\", sport_id: 1,\n"+
				"  phases: [\n"+
				"    {\"type\": \"block\", \"name\": \"Km 1-5\", \"distance_m\": 5000, \"intensity\": {\"hr_zone\": 3}},\n"+
				"    {\"type\": \"block\", \"name\": \"Km 5-15\", \"distance_m\": 10000, "+
				"\"intensity\": {\"hr_zone\": 1, \"zone_max\": 3}},\n"+
				"    {\"type\": \"block\", \"name\": \"Km 15-21\", \"distance_m\": 6100, "+
				"\"intensity\": {\"hr_zone\": 3, \"zone_max\": 4}}\n"+
				"  ]\n"+
				"Example D — 3 × (400 m Z4, 2 × (30 s Z5, 30 s easy), 2 min walk ended by a lap press), "+
				"a nested repeat:\n"+
				"  phases: [{\"type\": \"repeat\", \"reps\": 3, \"phases\": [\n"+
				"    {\"type\": \"block\", \"name\": \"400\", \"distance_m\": 400, \"intensity\": {\"hr_zone\": 4}},\n"+
				"    {\"type\": \"repeat\", \"reps\": 2, \"phases\": [\n"+
				"      {\"type\": \"block\", \"name\": \"Sprint\", \"duration_s\": 30, \"intensity\": {\"hr_zone\": 5}},\n"+
				"      {\"type\": \"block\", \"name\": \"Float\", \"duration_s\": 30, \"intensity\": {\"label\": \"easy\"}}]},\n"+
				"    {\"type\": \"block\", \"name\": \"Walk\", \"duration_s\": 120, \"manual\": true}]}]\n"+
				"Example E — run + bike brick: exercises: [{\"sport_id\": 1, \"duration_s\": 1800}, "+
				"{\"sport_id\": 2, \"distance_m\": 20000}]\n"+
				"Example F — 10 km race in 45 min: duration_s: 2700, distance_m: 10000\n"+
				"Each phase accepts an optional name (persisted verbatim by Polar); it defaults to "+
				"a type-derived label (\"Warm-up\", \"Block\", \"Work\", \"Recovery\", \"Cool-down\") when omitted.",
		),
		mcpgo.WithString("name", mcpgo.Required(),
			mcpgo.Description("Display name shown in the diary, 1–45 characters (an emoji counts 2) "+
				"(e.g. \"5x1km Threshold\"). If a name within the limit fails on trainingSessionTarget.name "+
				"(Polar's content filter), reword it or add a short prefix and retry.")),
		mcpgo.WithString("date", mcpgo.Required(),
			mcpgo.Description("Scheduled local date, ISO 8601 YYYY-MM-DD (e.g. 2026-06-02). "+
				"The server applies the account's timezone.")),
		mcpgo.WithString("time", mcpgo.DefaultString("18:00"),
			mcpgo.Description("Scheduled local start time, 24h HH:MM (default: 18:00).")),
		mcpgo.WithString("description",
			mcpgo.Description("Free-text notes for the workout (optional, ≤ 500 characters).")),
		targetGoalOptions(),
	)
	bindUI(&ct, "ui://polar-flow/targets.html")
	s.AddTool(ct, withLogging("create_training_target", CreateTrainingTargetHandler(fc)))

	ltt := mcpgo.NewTool("list_training_targets",
		mcpgo.WithDescription(
			"List scheduled (future or planned) Polar Flow training targets in a date range, "+
				"each with its numeric id, title, and start time. Use the ids with "+
				"get_training_target / update_training_target / delete_training_target. "+
				"Default range: today through +30 days.",
		),
		mcpgo.WithString("from_date",
			mcpgo.Description("Start date, ISO 8601 YYYY-MM-DD (default: today).")),
		mcpgo.WithString("to_date",
			mcpgo.Description("End date, ISO 8601 YYYY-MM-DD (default: today + 30 days).")),
	)
	bindUI(&ltt, "ui://polar-flow/targets.html")
	s.AddTool(ltt, withLogging("list_training_targets", ListTrainingTargetsHandler(fc)))

	s.AddTool(mcpgo.NewTool("delete_training_target",
		mcpgo.WithDescription(
			"Permanently delete a scheduled training target by its numeric id. Irreversible. "+
				"Use list_training_targets to find the id. Reports \"no target with id\" if the id "+
				"does not exist; another account's id is an error.\n\n"+
				"Hosts that support elicitation put the deletion to the user for confirmation "+
				"first; a result saying the user did not confirm means the target is still "+
				"there, and is not an error to retry around.",
		),
		mcpgo.WithNumber("target_id", mcpgo.Required(),
			mcpgo.Description("Numeric target id from create_training_target or list_training_targets.")),
	), withLogging("delete_training_target", DeleteTrainingTargetHandler(fc)))

	gtt := mcpgo.NewTool("get_training_target",
		mcpgo.WithDescription(
			"Return the full, server-normalized JSON of a single training target by id — "+
				"name, datetime, and the per-sport exercise targets with their rolled-up "+
				"phases. Always read with this before update_training_target so you can "+
				"preserve the existing structure (especially the exerciseTargets ids). "+
				"Note: on read-back the server fills phase durations (a DISTANCE phase shows "+
				"duration \"00:00:00\") and rolls each exerciseTarget's duration up from its phases. "+
				"description reads back as null when the target was created without one.",
		),
		mcpgo.WithNumber("target_id", mcpgo.Required(),
			mcpgo.Description("Numeric target id from list_training_targets.")),
	)
	bindUI(&gtt, "ui://polar-flow/targets.html")
	s.AddTool(gtt, withLogging("get_training_target", GetTrainingTargetHandler(fc)))

	utt := mcpgo.NewTool("update_training_target",
		mcpgo.WithDescription(
			"Full-replace edit of an existing training target. The whole target is overwritten "+
				"by the supplied fields, so always call get_training_target first, modify the "+
				"result, then send the complete body — anything omitted is cleared.\n\n"+
				"Same field semantics, units, and phases shape as create_training_target "+
				"(distances in metres, durations in seconds, intensity as a Polar zone 1–5 "+
				"on heart rate, power, or speed/pace). "+
				"You do not need to manage server-side ids: the tool reads the live target and "+
				"carries its exercise-target ids over for you, so the edit lands on the existing "+
				"target rather than colliding with it. The goal type may change (e.g. a VOLUME "+
				"target becoming PHASED). A multi-sport target must be updated with exercises "+
				"listing all its sports in order: Polar's update can neither add nor remove a "+
				"sport (delete and recreate the target for that). On success it returns the same "+
				"server-normalized view as get_training_target (name, datetime, and the "+
				"rolled-up exercise-target phases), so you do not need a follow-up "+
				"get_training_target to confirm the change landed.",
		),
		mcpgo.WithNumber("target_id", mcpgo.Required(),
			mcpgo.Description("Numeric id of the target to update (from list_training_targets).")),
		mcpgo.WithString("name", mcpgo.Required(),
			mcpgo.Description("Display name shown in the diary, 1–45 characters (an emoji counts 2). If a "+
				"name within the limit fails on trainingSessionTarget.name (Polar's content filter), reword "+
				"it or add a short prefix and retry.")),
		mcpgo.WithString("date", mcpgo.Required(),
			mcpgo.Description("Scheduled local date, ISO 8601 YYYY-MM-DD.")),
		mcpgo.WithString("time", mcpgo.DefaultString("18:00"),
			mcpgo.Description("Scheduled local start time, 24h HH:MM (default: 18:00).")),
		mcpgo.WithString("description",
			mcpgo.Description("Free-text notes for the workout (optional, ≤ 500 characters).")),
		targetGoalOptions(),
	)
	bindUI(&utt, "ui://polar-flow/targets.html")
	s.AddTool(utt, withLogging("update_training_target", UpdateTrainingTargetHandler(fc)))

	cws := mcpgo.NewTool("get_calendar_week_summary",
		mcpgo.WithDescription(
			"Return one summary entry per ISO week intersecting [from, to] — the right-hand "+
				"\"week totals\" strip in the Polar Flow diary. Use for weekly volume trends "+
				"rather than per-session detail. The range must be ≤ 45 days (wider is rejected "+
				"by the server); from_date must be on or before to_date. "+
				"Default range: today - 28 days through today. Each week: week (ISO week number), "+
				"week_start (its Monday, YYYY-MM-DD), number_of_sessions, total_duration_s (seconds), "+
				"total_distance_m (metres; manual sessions whose distance was only set per exercise "+
				"count 0), total_kcal, step_count (device steps). Weeks with nothing recorded are "+
				"omitted. Example: {\"week\":22,\"week_start\":\"2026-05-25\",\"number_of_sessions\":1,"+
				"\"total_duration_s\":1800,\"total_distance_m\":0,\"total_kcal\":250}.",
		),
		mcpgo.WithString("from_date",
			mcpgo.Description("Start date, ISO 8601 YYYY-MM-DD (default: today - 28 days).")),
		mcpgo.WithString("to_date",
			mcpgo.Description("End date, ISO 8601 YYYY-MM-DD (default: today). Must be within 45 days of from_date.")),
	)
	bindUI(&cws, "ui://polar-flow/calendar.html")
	s.AddTool(cws, withLogging("get_calendar_week_summary", GetCalendarWeekSummaryHandler(fc)))

	ps := mcpgo.NewTool("get_progress_summary",
		mcpgo.WithDescription(
			"Aggregated training totals over [from, to]: session count, total distance "+
				"(metres) and duration, time-in-HR-zone, per-sport distribution, and "+
				"training-benefit distribution. The headline tool for coaching context like "+
				"\"how is my training going this month?\". Accounts with no recorded sessions "+
				"return zeros rather than an error. Default range: today - 90 days through today.",
		),
		mcpgo.WithString("from_date",
			mcpgo.Description("Start date, ISO 8601 YYYY-MM-DD (default: today - 90 days).")),
		mcpgo.WithString("to_date",
			mcpgo.Description("End date, ISO 8601 YYYY-MM-DD (default: today).")),
		mcpgo.WithString("group", mcpgo.DefaultString("MONTH"),
			mcpgo.Description("Time-bucket granularity for the breakdown (NOT a sport filter): "+
				"\"MONTH\" (default; the only value verified live), likely also \"DAY\", \"WEEK\", "+
				"\"YEAR\". Affects how the per-time-slice breakdown is bucketed, not the headline totals.")),
		mcpgo.WithString("time_frame", mcpgo.DefaultString("3m"), mcpgo.Enum("6w", "3m", "1y"),
			mcpgo.Description("Bucket size for the per-time-slice breakdowns: \"6w\" (6 weeks), "+
				"\"3m\" (3 months), or \"1y\" (1 year). Default: \"3m\". Affects only how the "+
				"breakdown is grouped, not the headline totals.")),
	)
	bindUI(&ps, "ui://polar-flow/progress.html")
	s.AddTool(ps, withLogging("get_progress_summary", GetProgressSummaryHandler(fc)))

	ce := mcpgo.NewTool("get_calendar_events",
		mcpgo.WithDescription(
			"Return raw Polar Flow diary events in a date range — completed sessions, "+
				"scheduled training targets (type \"TRAININGTARGET\"), and other diary items. "+
				"Lower-level than list_training_targets / list_training_sessions; reach for "+
				"those typed tools first and use this when you need the unfiltered calendar. "+
				"Note: fields are polymorphic by event type — `start` is an ISO 8601 string "+
				"for TRAININGTARGET events but a numeric epoch (seconds) for EXERCISE events, "+
				"and `allDay` may be a boolean or a string. "+
				"Default range: today through +30 days.",
		),
		mcpgo.WithString("from_date",
			mcpgo.Description("Start date, ISO 8601 YYYY-MM-DD (default: today).")),
		mcpgo.WithString("to_date",
			mcpgo.Description("End date, ISO 8601 YYYY-MM-DD (default: today + 30 days).")),
	)
	bindUI(&ce, "ui://polar-flow/calendar.html")
	s.AddTool(ce, withLogging("get_calendar_events", GetCalendarEventsHandler(fc)))

	lts := mcpgo.NewTool("list_training_sessions",
		mcpgo.WithDescription(
			"List completed (already-performed) Polar Flow training sessions in a date range, "+
				"with each session's numeric id, sport, start time, distance, and duration. "+
				"Pass an id to get_training_session_summary or get_training_session_details "+
				"for more. For planned/future workouts use list_training_targets instead. "+
				"Default range: last 30 days.",
		),
		mcpgo.WithString("from_date",
			mcpgo.Description("Start date, ISO 8601 YYYY-MM-DD (default: today - 30 days).")),
		mcpgo.WithString("to_date",
			mcpgo.Description("End date, ISO 8601 YYYY-MM-DD (default: today).")),
	)
	bindUI(&lts, "ui://polar-flow/sessions.html")
	s.AddTool(lts, withLogging("list_training_sessions", ListTrainingSessionsHandler(fc)))

	gss := mcpgo.NewTool("get_training_session_summary",
		mcpgo.WithDescription(
			"Return the summary view of one completed training session by id: totals such as "+
				"duration, distance, average/max HR, calories, and sport, plus rpe — the user's "+
				"Rate of Perceived Exertion (1-10, null when never rated). Use "+
				"get_training_session_details for zones, interval reps and laps, and "+
				"get_training_session_samples for the HR / pace / power curves.",
		),
		mcpgo.WithNumber("session_id", mcpgo.Required(),
			mcpgo.Description("Numeric session id from list_training_sessions.")),
	)
	bindUI(&gss, "ui://polar-flow/sessions.html")
	s.AddTool(gss, withLogging("get_training_session_summary", GetTrainingSessionSummaryHandler(fc)))

	s.AddTool(mcpgo.NewTool("create_training_session",
		mcpgo.WithDescription(
			"Log a manually-entered, already-completed training session (the \"Manual "+
				"training result\" form in Polar Flow).\n\n"+
				"⚠ WRITES REAL DATA — the session lands in the diary and counts toward weekly "+
				"volume, progress summaries, and Polar's training-load model. It is NOT for "+
				"synthesizing test data on a production account. Only call this when the user "+
				"explicitly asks to log a session; never to fabricate history.\n\n"+
				"This logs an actual session (past). To plan a future workout, use "+
				"create_training_target instead.\n\n"+
				"Hosts that support elicitation put the write to the user for confirmation "+
				"first; a result saying the user did not confirm means nothing was written, "+
				"and is not an error to retry around.\n\n"+
				"Units: duration_s in SECONDS, distance_m in METRES, speed_kmh in km/h, "+
				"hr_avg / hr_max in bpm.\n\n"+
				"Example — a 30 min, 5 km easy run at avg 142 bpm on 25 May 2026 08:48:\n"+
				"  name: \"Easy 5km\", date: \"2026-05-25\", time: \"08:48\", duration_s: 1800,\n"+
				"  distance_m: 5000, hr_avg: 142, sport_id: 1",
		),
		mcpgo.WithString("name", mcpgo.Required(),
			mcpgo.Description("Display name shown in the diary (e.g. \"Easy 5km\").")),
		mcpgo.WithString("date", mcpgo.Required(),
			mcpgo.Description("Local date the session happened, ISO 8601 YYYY-MM-DD.")),
		mcpgo.WithString("time", mcpgo.DefaultString("18:00"),
			mcpgo.Description("Local start time, 24h HH:MM (default: 18:00).")),
		mcpgo.WithNumber("duration_s", mcpgo.Required(),
			mcpgo.Description("Elapsed duration in SECONDS (e.g. 1800 = 30 min).")),
		mcpgo.WithNumber("distance_m", mcpgo.DefaultNumber(0),
			mcpgo.Description("Distance in METRES (e.g. 5000 = 5 km; default: 0).")),
		mcpgo.WithNumber("kcal", mcpgo.DefaultNumber(0),
			mcpgo.Description("Kilocalories burned (default: 0).")),
		mcpgo.WithNumber("hr_avg",
			mcpgo.Description("Average heart rate in bpm. Omit or 0 to leave unset.")),
		mcpgo.WithNumber("hr_max",
			mcpgo.Description("Max heart rate in bpm. Omit or 0 to leave unset.")),
		mcpgo.WithNumber("speed_kmh",
			mcpgo.Description("Average speed in km/h. Omit or 0 to leave unset.")),
		mcpgo.WithNumber("sport_id", mcpgo.DefaultNumber(1),
			mcpgo.Description("Polar sport id (default 1 = running). Common ids: 2=cycling, "+
				"23=swimming, 15=strength_training, 11=hiking, 68=triathlon. "+
				"Call list_sports for the full id→name catalogue.")),
		mcpgo.WithString("note",
			mcpgo.Description("Free-text note for the session (optional).")),
	), withLogging("create_training_session", CreateTrainingSessionHandler(fc)))

	gsd := mcpgo.NewTool("get_training_session_details",
		mcpgo.WithDescription(
			"Return the detail of one completed training session, compact enough to read whole:\n"+
				"  • per exercise: duration_s, distance_m, calories, ascent/descent_m, and avg/max/min of "+
				"hr_bpm, speed_kmh, power_w, cadence;\n"+
				"  • zones — time_s (and distance_m for speed) in each HR / speed / power zone, with the "+
				"zone bounds in bpm, km/h, W;\n"+
				"  • target.reps — when the session was started from a planned training target, one row "+
				"per executed phase repetition in order (warm-up, each work and recovery rep, cool-down): "+
				"phase name, start_s/end_s from the exercise start, duration_s, distance_m, avg/max speed "+
				"in km/h with pace_s_per_km, avg/max HR, power, cadence, the planned target_zone and "+
				"in_zone_s. Comparing reps answers \"how even were my intervals\" and shows HR drift "+
				"across reps;\n"+
				"  • laps (raw, when pressed or auto-lapped) and hills (detected climbs/descents);\n"+
				"  • samples — which recorded series get_training_session_samples can return.\n"+
				"The per-second sample traces are not included; fetch them resampled with "+
				"get_training_session_samples, and the GPS fixes with get_training_session_track. A manually "+
				"entered session has no zones, reps, samples or track."),
		mcpgo.WithNumber("session_id", mcpgo.Required(),
			mcpgo.Description("Numeric session id from list_training_sessions.")),
	)
	bindUI(&gsd, "ui://polar-flow/sessions.html")
	s.AddTool(gsd, withLogging("get_training_session_details", GetTrainingSessionDetailsHandler(fc)))

	s.AddTool(mcpgo.NewTool("get_training_session_samples",
		mcpgo.WithDescription(
			"Return a completed session's recorded curves — heart rate, speed or pace, power, cadence, "+
				"altitude, distance — averaged into fixed time buckets, as columns of equal length "+
				"(t_s = bucket start in seconds from the exercise start; a bucket without a reading is "+
				"null). Use it to look inside a session: HR drift within a steady effort or a rep, pace "+
				"fade, how quickly HR recovered between reps. Narrow the window to one interval with rep "+
				"(the index from get_training_session_details' target.reps) or with from_s/to_s, and keep "+
				"the resolution coarse — a 1 h run at the default 60 s is 60 rows. At most "+
				strconv.Itoa(convert.MaxSamplePoints)+" rows: a finer resolution is coarsened to fit "+
				"(resolution_s in the result is the one used). Manually entered sessions have no samples.\n\n"+
				"Example — HR and pace through the 4th rep, every 15 s:\n"+
				"  {\"session_id\": 9000000001, \"rep\": 4, \"metrics\": [\"hr\", \"pace\"], \"resolution_s\": 15}",
		),
		mcpgo.WithNumber("session_id", mcpgo.Required(),
			mcpgo.Description("Numeric session id from list_training_sessions.")),
		mcpgo.WithArray("metrics",
			mcpgo.Items(map[string]any{"type": "string", "enum": convert.SampleMetricNames}),
			mcpgo.Description("Series to return (default [\"hr\", \"speed\"]): hr (bpm), speed (km/h), "+
				"pace (seconds per km, from the bucket's average speed), power (W), cadence (rpm / steps per "+
				"minute), altitude (m), distance (cumulative m, last value in the bucket), temperature (°C).")),
		mcpgo.WithInteger("resolution_s", mcpgo.Min(1), mcpgo.Max(3600), mcpgo.DefaultNumber(defaultSampleResolutionS),
			mcpgo.Description("Bucket width in seconds (default 60). Recording is 1 s.")),
		mcpgo.WithInteger("rep", mcpgo.Min(1),
			mcpgo.Description("Limit to one rep of the planned target: its 1-based index in "+
				"get_training_session_details' target.reps. Not combinable with from_s/to_s.")),
		mcpgo.WithInteger("from_s", mcpgo.Min(0),
			mcpgo.Description("Window start in seconds from the exercise start (default 0).")),
		mcpgo.WithInteger("to_s", mcpgo.Min(1),
			mcpgo.Description("Window end in seconds from the exercise start (default: the end).")),
		mcpgo.WithInteger("exercise_id", mcpgo.Min(1),
			mcpgo.Description("Exercise of a multi-sport session (default: the first).")),
	), withLogging("get_training_session_samples", GetTrainingSessionSamplesHandler(fc)))

	s.AddTool(mcpgo.NewTool("get_training_session_track",
		mcpgo.WithDescription(
			"Return a completed session's GPS track — the fixes Flow recorded during the effort, as "+
				"points with their offset from the start and their position. Use it to see where the "+
				"session went, to build a GPX/TCX file, or to compare two runs of the same route. The "+
				"same details response carries the track; get_training_session_samples does not return it "+
				"(it only resamples the even series). Long tracks are evenly down-sampled to max_points "+
				"(default 1000; first and last kept) — point_count is always the full count. "+
				"distance_m is the haversine sum over the full track, and can be higher than the "+
				"session's own distance_m because GPS jitter adds up. Manually entered sessions and "+
				"indoor sports have no GPS and answer with a notice.\n\n"+
				"Example — 200 evenly spaced fixes of a recorded run: "+
				"{\"session_id\": 9000000001, \"max_points\": 200}",
		),
		mcpgo.WithInteger("session_id", mcpgo.Required(), mcpgo.Min(1),
			mcpgo.Description("Numeric session id from list_training_sessions.")),
		mcpgo.WithInteger("exercise_id", mcpgo.Min(1),
			mcpgo.Description("Exercise of a multi-sport session (default: the first).")),
		mcpgo.WithInteger("max_points", mcpgo.DefaultNumber(defaultTrackMaxPoints), mcpgo.Min(2), mcpgo.Max(maxTrackMaxPoints),
			mcpgo.Description("Maximum points to return (2–10000, default 1000). Fixes are ~1 s apart.")),
	), withLogging("get_training_session_track", GetTrainingSessionTrackHandler(fc)))

	registerFavoriteAndSessionEditTools(s, fc)
	registerProfileAndActivityTools(s, fc)
}

// targetGoalDoc explains how the goal arguments of create/update_training_target
// pick the target type.
const targetGoalDoc = "Goal — the arguments given decide the target type:\n" +
	"  • no goal (no duration_s, distance_m, kcal or phases) → FREE: just the sport on that day.\n" +
	"  • exactly one of duration_s, distance_m or kcal → VOLUME (e.g. 35 min easy, 10 km, 500 kcal).\n" +
	"  • duration_s AND distance_m → STEADY_RACE_PACE: the watch paces you to that distance in that " +
	"time (10 km in 45 min = 4:30/km); kcal may be added.\n" +
	"  • phases → PHASED: a structured workout; kcal may be added, duration_s / distance_m may not " +
	"(Polar totals the phases).\n" +
	"  • several sports in one target (brick, duathlon): exercises: [{sport_id, + one goal as above}, …] " +
	"instead of sport_id / duration_s / distance_m / kcal / phases. Every sport must have the same " +
	"kind of goal (all phases, all one volume metric, all a race pace, or none)."

// phasesDoc documents the phases array.
const phasesDoc = "Ordered workout phases (a PHASED goal). Each phase is one of:\n" +
	"  • warmup / block / cooldown — one continuous phase with exactly one goal: duration_s " +
	"(1–359999 s) or distance_m (1–9 999 000 m). Optional intensity, name, and manual: true (the " +
	"watch waits for a lap press instead of moving on when the goal is reached). The three differ " +
	"only in their default name, so use them anywhere and as often as needed: a run split into km " +
	"segments (\"5 km Z3, then 10 km Z1–Z3, then 6.1 km Z3–Z4\") is a list of blocks, and one " +
	"continuous effort (\"40 min at threshold\") is one block.\n" +
	"  • repeat — reps (2–99) times either a phases array (any phases: work / float / work …, and one " +
	"more level of repeat — never as its last phase, which Polar would flatten), or the shorthand " +
	"goal {distance_m | duration_s} + intensity + manual for the work interval with an optional " +
	"recovery {duration_s | distance_m, intensity, manual, name} after it.\n" +
	"Limits (Polar's editor): at most 20 phases as written (a repeat's content counted once), 200 " +
	"once repeats are unrolled, and repeats nested 2 deep."

// targetGoalOptions are the goal arguments shared by create_training_target and
// update_training_target (both take a full create-style body), kept in one
// place so the two tools cannot drift.
func targetGoalOptions() mcpgo.ToolOption {
	return func(t *mcpgo.Tool) {
		for _, opt := range []mcpgo.ToolOption{
			mcpgo.WithNumber("sport_id", mcpgo.DefaultNumber(1),
				mcpgo.Description("Polar sport id (default 1 = running). Common ids: 2=cycling, "+
					"23=swimming, 15=strength_training, 11=hiking, 68=triathlon. "+
					"Call list_sports for the full id→name catalogue.")),
			mcpgo.WithNumber("duration_s",
				mcpgo.Description("Total duration in SECONDS, 1–359999 (99:59:59), e.g. 2100 = 35 min. Alone: a "+
					"VOLUME goal; with distance_m: a race pace. Not with phases.")),
			mcpgo.WithNumber("distance_m",
				mcpgo.Description("Total distance in METRES, 1–9 999 000, e.g. 10000 = 10 km. Alone: a VOLUME "+
					"goal; with duration_s: a race pace. Not with phases.")),
			mcpgo.WithNumber("kcal",
				mcpgo.Description("Calories in kcal, 1–65535. Alone: a VOLUME calorie goal; may also accompany "+
					"a race pace (duration_s + distance_m) or phases.")),
			mcpgo.WithArray("phases", mcpgo.Description(phasesDoc), mcpgo.Items(phaseItemSchema(0))),
			mcpgo.WithArray("exercises",
				mcpgo.Description("Multi-sport target: one entry per sport, in order, each with sport_id and "+
					"its own goal (duration_s / distance_m / kcal / phases, same rules as the single-sport "+
					"arguments, which must then be omitted). All entries need the same kind of goal."),
				mcpgo.Items(exerciseItemSchema())),
		} {
			opt(t)
		}
	}
}

// exerciseItemSchema is the JSON-schema of one exercises[] entry.
func exerciseItemSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"sport_id":   map[string]any{"type": "integer", "minimum": 1, "description": "Polar sport id (see list_sports)."},
			"duration_s": map[string]any{"type": "integer", "minimum": 1, "maximum": maxGoalDurationS, "description": "Duration in seconds."},
			"distance_m": map[string]any{"type": "number", "minimum": 1, "maximum": maxGoalDistanceM, "description": "Distance in metres."},
			"kcal":       map[string]any{"type": "integer", "minimum": 1, "maximum": maxGoalKcal, "description": "Calories in kcal."},
			"phases":     map[string]any{"type": "array", "description": "This sport's phases (same shape as phases).", "items": phaseItemSchema(0)},
		},
		"required": []string{"sport_id"},
	}
}

// intensitySchema is the JSON-schema of a phase's intensity object.
func intensitySchema() map[string]any {
	return map[string]any{
		"type": "object",
		"description": "Target intensity on exactly one metric: heart rate, power, or speed/pace. Set at " +
			"most one of hr_zone, power_zone, speed_zone, or label; if more than one is given the " +
			"precedence is hr_zone > power_zone > speed_zone > label. Add zone_max to make the " +
			"zone a range: {hr_zone: 1, zone_max: 3} targets Z1–Z3. Omit entirely for open " +
			"intensity (no zone).\n\n" +
			"All three zone numbers (hr_zone, power_zone, speed_zone) are Polar zone INDICES " +
			"1–5, NOT raw bpm/watts/km-h thresholds — Polar Flow does not accept literal " +
			"physical-unit bounds on a phase. Each zone's actual bpm / watt / km-h range is " +
			"computed server-side from the athlete's sport profile (max HR, MAS, MAP / FTP). " +
			"To turn a pace, wattage or bpm into a zone number, call get_training_zones with " +
			"the same sport_id and pick the zone whose range contains it.",
		"properties": map[string]any{
			"label":      map[string]any{"type": "string", "enum": []string{"easy", "aerobic", "tempo", "threshold", "vo2max"}, "description": "Effort label, mapped to an HR zone."},
			"hr_zone":    map[string]any{"type": "integer", "minimum": 1, "maximum": 5, "description": "Polar heart-rate zone 1–5: the lower bound, and the upper one too unless zone_max is set."},
			"power_zone": map[string]any{"type": "integer", "minimum": 1, "maximum": 5, "description": "Polar power zone 1–5 (index, not watts), the lower bound, and the upper one too unless zone_max is set. Meant for power-capable sports (e.g. cycling, sport_id 2) — Polar stores it on any sport."},
			"speed_zone": map[string]any{"type": "integer", "minimum": 1, "maximum": 5, "description": "Polar speed/pace zone 1–5 (index, not km/h or min/km): the lower bound, and the upper one too unless zone_max is set."},
			"zone_max":   map[string]any{"type": "integer", "minimum": 1, "maximum": 5, "description": "Optional upper bound of a zone range (1–5, ≥ the hr_zone / power_zone / speed_zone given). Not used with label."},
		},
	}
}

// phaseItemSchema returns the JSON-schema for one entry of a phases array at
// the given repeat depth (0 = top level). The depth limit is encoded
// structurally: a repeat's phases use the next level, and the deepest level
// offers no repeat.
func phaseItemSchema(depth int) map[string]any {
	types := []string{"warmup", "block", "repeat", "cooldown"}
	if depth >= maxRepeatDepth {
		types = []string{"warmup", "block", "cooldown"}
	}
	manual := map[string]any{"type": "boolean", "description": "true = the watch waits for a lap press to start the next phase instead of moving on when the goal is reached. Default false."}
	props := map[string]any{
		"type": map[string]any{
			"type": "string",
			"enum": types,
			"description": "Phase kind. warmup / block / cooldown are one continuous phase (goal: duration_s " +
				"or distance_m at this level); repeat repeats its phases (or its goal/recovery shorthand) reps times.",
		},
		"name": map[string]any{
			"type": "string",
			"description": "Optional free-text label for this phase, persisted verbatim by Polar and " +
				"shown per-phase in the workout breakdown. For a shorthand repeat this names the work " +
				"interval (recovery has its own recovery.name). Defaults to a label derived from the " +
				"phase type when omitted (\"Warm-up\", \"Block\", \"Work\", \"Cool-down\"). At most 45 characters.",
		},
		"duration_s": map[string]any{"type": "integer", "minimum": 1, "maximum": maxGoalDurationS,
			"description": "warmup / block / cooldown goal: phase length in seconds. Give exactly one of duration_s or distance_m."},
		"distance_m": map[string]any{"type": "number", "minimum": 1, "maximum": maxGoalDistanceM,
			"description": "warmup / block / cooldown goal: phase distance in metres (5 km = 5000). Give exactly one of duration_s or distance_m."},
		"intensity": intensitySchema(),
		"manual":    manual,
	}
	if depth < maxRepeatDepth {
		nested := " (no further repeat at this depth)."
		if depth+1 < maxRepeatDepth {
			nested = ", including one more repeat (not as the last one)."
		}
		props["reps"] = map[string]any{"type": "integer", "minimum": minRepeatCount, "maximum": maxRepeatCount,
			"description": "repeat: how many times its phases run (2–99)."}
		props["phases"] = map[string]any{
			"type": "array",
			"description": "repeat: the phases to repeat, in order — any number of phases" + nested +
				" Give either phases or the goal/intensity/recovery shorthand.",
			"items": phaseItemSchema(depth + 1),
		}
		props["goal"] = map[string]any{
			"type":        "object",
			"description": "repeat shorthand: the work interval's goal. Set exactly one of distance_m or duration_s.",
			"properties": map[string]any{
				"distance_m": map[string]any{"type": "number", "description": "Goal distance in metres (e.g. 1000 = 1 km)."},
				"duration_s": map[string]any{"type": "integer", "description": "Goal duration in seconds."},
			},
		}
		props["recovery"] = map[string]any{
			"type":        "object",
			"description": "repeat shorthand: optional recovery after each work interval.",
			"properties": map[string]any{
				"duration_s": map[string]any{"type": "integer", "description": "Recovery duration in seconds."},
				"distance_m": map[string]any{"type": "number", "description": "Recovery distance in metres (instead of duration_s)."},
				"name":       map[string]any{"type": "string", "description": "Optional free-text label for the recovery phase (default \"Recovery\")."},
				"intensity":  intensitySchema(),
				"manual":     manual,
			},
		}
	}
	return map[string]any{"type": "object", "properties": props, "required": []string{"type"}}
}
