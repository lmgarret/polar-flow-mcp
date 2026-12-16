package mcp

import (
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/lmgarret/polar-flow-mcp/internal/flow"
)

// MCP-app pages for the tools below.
const (
	zonesUI    = "ui://polar-flow/zones.html"
	activityUI = "ui://polar-flow/activity.html"
	sleepUI    = "ui://polar-flow/sleep.html"
)

// registerProfileAndActivityTools registers the sport-profile writes and the
// 24/7 activity and sleep reads. Behaviour, limits and quirks come from
// internal/flow/openapi.yaml (sport profiles probed live 2026-09-29/30;
// activity and sleep units read from the Flow web UI's bundle).
//
//nolint:funlen // declarative tool table
func registerProfileAndActivityTools(s *server.MCPServer, fc *flow.Client) {
	sportIDOpt := mcpgo.WithInteger("sport_id", mcpgo.Required(), mcpgo.Min(1),
		mcpgo.Description("Polar sport id (1 = running, 2 = cycling, 23 = swimming; list_sports has them all). "+
			"A sport has at most one profile."))

	addWithUI(s, zonesUI, mcpgo.NewTool("create_sport_profile",
		mcpgo.WithDescription(
			"Create the sport profile for a sport, with Polar's default settings and training zones "+
				"(the \"Sport profiles\" page in Flow). A profile is what makes a sport's zones editable "+
				"(update_training_zones) and puts the sport on a paired watch after its next sync. "+
				"Idempotent: if the sport already has a profile, nothing changes and the stored one is "+
				"returned. Returns the profile's heart-rate / speed / power zones like get_training_zones.\n\n"+
				"Example: {\"sport_id\": 2} creates a cycling profile.",
		),
		sportIDOpt,
	), withLogging("create_sport_profile", CreateSportProfileHandler(fc)))

	addWithUI(s, zonesUI, mcpgo.NewTool("update_training_zones",
		mcpgo.WithDescription(
			"Set a sport's heart-rate, speed or power training zones by hand, or reset them to Polar's "+
				"computed defaults. The sport needs a stored profile (create_sport_profile). Zone lists not "+
				"mentioned are left as they are. Returns the saved zones (read back), like get_training_zones. "+
				"A paired watch picks the change up on its next sync.\n\n"+
				"Each list is given as ascending zone BOUNDARIES, Z1 lower first: zone n is "+
				"[value n, value n+1), and zones are contiguous by construction.\n"+
				"  • heart_rate_bpm — exactly 6 whole numbers, 15–240 bpm, each zone ≥ 2 bpm wide.\n"+
				"  • speed_kmh — 5 or 6 numbers, 1–399 km/h (give 5 for an open-ended top zone). "+
				"Always km/h, even for sports the watch shows as pace: 5:00 min/km = 12 km/h.\n"+
				"  • power_w — 5 or 6 whole numbers, 0–2000 W, each zone ≥ 2 W wide (5 = open top zone).\n"+
				"  • reset — zone types to return to Polar's defaults (computed from max HR, MAS, MAP / FTP).\n"+
				"Swimming and strength-type sports have heart-rate zones only.\n\n"+
				"Example — running HR zones from a 192 bpm max, and speed back to defaults:\n"+
				"  {\"sport_id\": 1, \"heart_rate_bpm\": [115, 134, 153, 172, 182, 192], \"reset\": [\"speed\"]}",
		),
		sportIDOpt,
		mcpgo.WithArray("heart_rate_bpm", mcpgo.WithNumberItems(),
			mcpgo.Description("6 ascending whole-number boundaries in bpm (Z1 lower … Z5 upper), 15–240, "+
				"each zone ≥ 2 bpm. E.g. [95, 114, 133, 152, 171, 190].")),
		mcpgo.WithArray("speed_kmh", mcpgo.WithNumberItems(),
			mcpgo.Description("5 or 6 ascending boundaries in km/h (Z1 lower … Z5 upper; 5 values = open-ended "+
				"Z5), 1–399. E.g. [9.5, 12, 14.6, 17.2, 19.8].")),
		mcpgo.WithArray("power_w", mcpgo.WithNumberItems(),
			mcpgo.Description("5 or 6 ascending whole-number boundaries in watts (5 values = open-ended Z5), "+
				"0–2000, each zone ≥ 2 W. E.g. [138, 188, 225, 263, 300].")),
		mcpgo.WithArray("reset",
			mcpgo.Items(map[string]any{"type": "string", "enum": []string{"heart_rate", "speed", "power"}}),
			mcpgo.Description("Zone types to reset to Polar's computed defaults. Cannot be combined with "+
				"setting the same type.")),
	), withLogging("update_training_zones", UpdateTrainingZonesHandler(fc)))

	s.AddTool(mcpgo.NewTool("delete_sport_profile",
		mcpgo.WithDescription(
			"Delete a sport's profile — its training zones and watch settings for that sport (a paired "+
				"watch drops the sport on its next sync). The zones fall back to Polar's defaults, which "+
				"get_training_zones still reports. Polar refuses to delete the account's last profile. "+
				"Reports \"nothing to delete\" when the sport has no profile.\n\n"+
				"Hosts that support elicitation put the deletion to the user for confirmation first; a "+
				"result saying the user did not confirm means the profile is still there, and is not an "+
				"error to retry around.",
		),
		sportIDOpt,
	), withLogging("delete_sport_profile", DeleteSportProfileHandler(fc)))

	addWithUI(s, activityUI, mcpgo.NewTool("get_daily_activity",
		mcpgo.WithDescription(
			"24/7 activity per day from a Polar device (the Flow diary's \"Activity\" view): steps, "+
				"step distance (metres), active time (seconds), calories, % of the daily activity goal, "+
				"inactivity alerts, the night's sleep time (seconds), time per intensity band (sleep / "+
				"sedentary / light / moderate / vigorous, seconds), the day's low / high and night-low "+
				"heart rate (bpm), and Polar's activity-benefit feedback. A single-day call also returns "+
				"the intraday activity and heart-rate curves (10-minute points, local HH:MM).\n\n"+
				"Days without synced device data (including future days) have has_data false and null "+
				"metrics — Flow reports them as zeros, which are not real readings. heart_rate, intensity "+
				"and benefit are null when Flow has nothing for them. Range ≤ 31 days; default: the last 7 days.\n\n"+
				"Example: {\"from_date\": \"2026-09-29\", \"to_date\": \"2026-09-29\"} for one day with curves.",
		),
		mcpgo.WithString("from_date",
			mcpgo.Description("First day, ISO 8601 YYYY-MM-DD (default: today - 6 days).")),
		mcpgo.WithString("to_date",
			mcpgo.Description("Last day, ISO 8601 YYYY-MM-DD (default: today). At most 31 days after from_date.")),
	), withLogging("get_daily_activity", GetDailyActivityHandler(fc)))

	addWithUI(s, sleepUI, mcpgo.NewTool("get_sleep",
		mcpgo.WithDescription(
			"Recorded nights of sleep from a Polar device (Flow's sleep report), each keyed by the date "+
				"the user woke up: fell-asleep and woke-up times (local, ISO 8601), time asleep (seconds), "+
				"Sleep Score (0–100), continuity (1–5), sleep cycles, the user's own rating, time in light / "+
				"deep / REM sleep and interruptions (seconds; stages is null on nights without Sleep Plus "+
				"Stages), and a hypnogram (segments in seconds after falling asleep; stage is wake, light, "+
				"deep, rem or unknown — or sleep on nights without stages). Also returns averages over "+
				"the range. Empty when no sleep-tracking device is synced.\n\n"+
				"Three Sleep charge verdicts, computed like the Flow web UI (the API returns none): "+
				"score_28d_avg — the rolling 28-day average of the RAW Sleep Scores of the scored nights "+
				"(score > 0) in [night − 27 days, night], rounded to an integer; score_28d_diff — the "+
				"night's raw score minus that baseline, rounded to 2 decimals; sleep_status — the diff "+
				"classified <= -10 much_below_usual, < -3.33 below_usual, < 3.33 usual, <= 10 "+
				"above_usual, otherwise much_above_usual. The classification uses the raw score, never "+
				"the display-rounded score. Null rules: a night without a score gets no diff/status "+
				"(score_28d_avg can still be set from other scored nights in its window), and all three "+
				"stay null when the window holds no scored night.\n\n"+
				"To compute the baseline the tool automatically reads 27 days of history before "+
				"from_date (one extra read; ranges near the 365-day cap fetch history and requested "+
				"range as two reads); averages cover only the requested range.\n\n"+
				"Range ≤ 365 days; default: the last 14 nights. Example: {\"from_date\": \"2026-12-16\", "+
				"\"to_date\": \"2026-12-16\"} returns the captured night as {\"date\":\"2026-12-16\","+
				"\"fell_asleep\":\"2026-12-15T23:10:00\",\"woke_up\":\"2026-12-16T06:55:00\","+
				"\"sleep_s\":27900,\"score\":78.5,\"score_28d_avg\":71,\"score_28d_diff\":7.46,"+
				"\"sleep_status\":\"above_usual\", ...} (other fields elided).",
		),
		mcpgo.WithString("from_date",
			mcpgo.Description("First wake-up date, ISO 8601 YYYY-MM-DD (default: today - 13 days).")),
		mcpgo.WithString("to_date",
			mcpgo.Description("Last wake-up date, ISO 8601 YYYY-MM-DD (default: today). At most 365 days after from_date.")),
	), withLogging("get_sleep", GetSleepHandler(fc)))

	s.AddTool(mcpgo.NewTool("get_nightly_recharge",
		mcpgo.WithDescription(
			"Nightly Recharge records from a Polar device (Flow's nightly recovery view), one per "+
				"recorded night: mean R-R interval (rri_ms), RMSSD heart-rate variability (rmssd_ms) "+
				"and mean respiration interval (respiration_interval_ms), each with its 28-day average "+
				"(rri_28d_avg_ms, rmssd_28d_avg_ms, respiration_interval_28d_avg_ms), all in "+
				"milliseconds; the Nightly Recovery Indicator (recovery_indicator), ANS rate "+
				"(ans_rate) and ANS status (ans_status). Any metric Flow has not recorded is JSON null. "+
				"Days are sorted ascending by date. Empty when no nightly-recovery-capable device is "+
				"synced.\n\n"+
				"Three status verdicts, computed like the Flow web UI (the API returns none): "+
				"recovery_status — the recovery indicator 1..6 as very_poor, poor, compromised, ok, "+
				"good or very_good, null when the indicator is missing or outside 1..6; "+
				"ans_charge_status — from ans_status: < -6 much_below_usual, < -2 below_usual, "+
				"< 2 usual, < 6 above_usual, otherwise much_above_usual, null when ans_status is "+
				"null; sleep_status — the night's raw Sleep Score minus its rolling 28-day average, "+
				"classified <= -10 much_below_usual, < -3.33 below_usual, < 3.33 usual, <= 10 "+
				"above_usual, otherwise much_above_usual. sleep_status comes from an extra "+
				"sleep/report read (27 days of history before from_date for the baseline) and is "+
				"null when no scored sleep night matches the date.\n\n"+
				"Range ≤ 365 days; default: the last 14 days. Requests go to "+
				"/api/nightly-recovery/{from}/{to} with X-Requested-With: XMLHttpRequest.\n\n"+
				"Example: {\"from_date\": \"2026-12-16\", \"to_date\": \"2026-12-16\"} returns "+
				"{\"type\":\"nightly_recharge\",\"from_date\":\"2026-12-16\",\"to_date\":\"2026-12-16\","+
				"\"days\":[{\"date\":\"2026-12-16\",\"rri_ms\":1108,\"rri_28d_avg_ms\":1115,"+
				"\"rmssd_ms\":49,\"rmssd_28d_avg_ms\":53.7,\"respiration_interval_ms\":4401,"+
				"\"respiration_interval_28d_avg_ms\":4430.7,\"recovery_indicator\":3,"+
				"\"recovery_status\":\"compromised\",\"ans_status\":-5.56885,\"ans_rate\":2,"+
				"\"ans_charge_status\":\"below_usual\",\"sleep_status\":\"above_usual\"}]}.",
		),
		mcpgo.WithString("from_date",
			mcpgo.Description("First night's date, ISO 8601 YYYY-MM-DD (default: today - 13 days).")),
		mcpgo.WithString("to_date",
			mcpgo.Description("Last night's date, ISO 8601 YYYY-MM-DD (default: today). "+
				"At most 364 days after from_date (365 days inclusive).")),
	), withLogging("get_nightly_recharge", GetNightlyRechargeHandler(fc)))
}
