package convert

import (
	"encoding/json"
	"time"

	"github.com/go-faster/jx"

	"github.com/lmgarret/polar-flow-mcp/internal/flow/gen"
)

// This file holds the canonical response DTOs and their gen.* → DTO mappers.
// Each DTO uses the conventions documented in units.go: durations in seconds
// (*_s), distances in metres (*_m), heart rate in bpm, ISO datetimes, and
// pointer/omitempty fields for values that are genuinely absent (so Flow's ""
// / -1 / " " sentinels never leak to the caller).
//
// Field names are chosen to match what the MCP-app UIs already read as their
// first choice (e.g. session_duration_s, total_duration_s, number_of_sessions),
// so normalising the output completes the contract the UIs were coded against.

// SessionListItem is the canonical shape for one entry of list_training_sessions,
// mapped from gen.TrainingSessionSummary (whose duration is milliseconds, whose
// startDate is space-separated, and whose calorie/HR field names differ from the
// create and summary endpoints).
type SessionListItem struct {
	ID                int64    `json:"id"`
	SportID           int      `json:"sport_id"`
	SportName         string   `json:"sport_name,omitempty"`
	SportCategory     string   `json:"sport_category,omitempty"`
	StartTime         string   `json:"start_time,omitempty"`
	SessionDurationS  int      `json:"session_duration_s"`
	DistanceM         *float64 `json:"distance_m,omitempty"`
	HRAvg             *int     `json:"hr_avg,omitempty"`
	Calories          *int     `json:"calories,omitempty"`
	RecoveryTimeS     *int     `json:"recovery_time_s,omitempty"`
	Note              string   `json:"note,omitempty"`
	HasTrainingTarget bool     `json:"has_training_target"`
	IsTest            bool     `json:"is_test"`
}

// FromWireSessionListItem maps one gen.TrainingSessionSummary to the canonical
// SessionListItem.
func FromWireSessionListItem(s gen.TrainingSessionSummary) SessionListItem {
	item := SessionListItem{
		ID:               s.ID,
		SportID:          s.SportId,
		SessionDurationS: MillisToSeconds(int64(s.Duration)),
		StartTime:        NormalizeWireDatetime(s.StartDate),
	}
	if v, ok := s.SportName.Get(); ok {
		item.SportName = v
	}
	item.SportCategory = SportCategory(item.SportName, item.SportID)
	if v, ok := s.Distance.Get(); ok {
		item.DistanceM = &v
	}
	if v, ok := s.HrAvg.Get(); ok {
		item.HRAvg = &v
	}
	if v, ok := s.Calories.Get(); ok {
		item.Calories = &v
	}
	if v, ok := s.RecoveryTime.Get(); ok {
		// recoveryTime is milliseconds here (cross-checked: the list's
		// integer value equals the summary's ISO "PTxxH..S" for the same
		// session), so normalise to seconds like every other duration.
		secs := MillisToSeconds(int64(v))
		item.RecoveryTimeS = &secs
	}
	if v, ok := s.Note.Get(); ok {
		item.Note = CleanNote(v)
	}
	if v, ok := s.HasTrainingTarget.Get(); ok {
		item.HasTrainingTarget = v
	}
	if v, ok := s.IsTest.Get(); ok {
		item.IsTest = v
	}
	return item
}

// FromWireSessionList maps a slice of gen.TrainingSessionSummary to canonical
// items.
func FromWireSessionList(in []gen.TrainingSessionSummary) []SessionListItem {
	out := make([]SessionListItem, 0, len(in))
	for _, s := range in {
		out = append(out, FromWireSessionListItem(s))
	}
	return out
}

// SessionSummary is the canonical shape for get_training_session_summary,
// mapped from gen.SessionSummary (whose duration is an ISO 8601 "PTxxM" string
// and whose top-level distance/sportId are often null).
type SessionSummary struct {
	ID               *int64   `json:"id,omitempty"`
	Name             string   `json:"name,omitempty"`
	SportID          *int     `json:"sport_id,omitempty"`
	SportCategory    string   `json:"sport_category,omitempty"`
	StartTime        string   `json:"start_time,omitempty"`
	StopTime         string   `json:"stop_time,omitempty"`
	SessionDurationS *int     `json:"session_duration_s,omitempty"`
	DistanceM        *float64 `json:"distance_m,omitempty"`
	HRAvg            *int     `json:"hr_avg,omitempty"`
	HRMax            *int     `json:"hr_max,omitempty"`
	Calories         *int     `json:"calories,omitempty"`
	TrainingLoad     *float64 `json:"training_load,omitempty"`
	Note             string   `json:"note,omitempty"`
	// Feeling is the user's 1 (worst) – 5 (best) rating, mapped from Flow's
	// inverted 0–1 wire scale; null when never set or cleared.
	Feeling *int `json:"feeling"`
	// RPE is the user's Rate of Perceived Exertion (1–10), mapped from the
	// stored rpevalue enum key; null when never rated or the key is unknown.
	RPE *int `json:"rpe"`
}

// FromWireSessionSummary maps gen.SessionSummary to the canonical SessionSummary.
func FromWireSessionSummary(s *gen.SessionSummary) SessionSummary {
	out := SessionSummary{}
	if s == nil {
		return out
	}
	if v, ok := s.ID.Get(); ok {
		out.ID = &v
	}
	if v, ok := s.SportId.Get(); ok {
		out.SportID = &v
	}
	if v, ok := s.StartDate.Get(); ok {
		out.StartTime = NormalizeWireDatetime(v)
	}
	if v, ok := s.StopTime.Get(); ok {
		out.StopTime = NormalizeWireDatetime(v)
	}
	if v, ok := s.Duration.Get(); ok {
		if secs, parsed := ISO8601DurationToSeconds(v); parsed {
			out.SessionDurationS = &secs
		}
	}
	if v, ok := s.Distance.Get(); ok {
		out.DistanceM = &v
	}
	if v, ok := s.HrAverage.Get(); ok {
		out.HRAvg = &v
	}
	if v, ok := s.HrMax.Get(); ok {
		out.HRMax = &v
	}
	if v, ok := s.KiloCalories.Get(); ok {
		out.Calories = &v
	}
	if v, ok := s.TrainingLoad.Get(); ok {
		out.TrainingLoad = &v
	}
	if v, ok := s.TrainingSessionName.Get(); ok {
		out.Name = v
	}
	if v, ok := s.Note.Get(); ok {
		out.Note = CleanNote(v)
	}
	fillSessionFeelingAndSport(&out, s)
	out.RPE = sessionRPE(s.TrainingLoadPro)
	return out
}

// sessionRPE decodes the untyped trainingLoadPro payload down to the RPE
// enum key and maps it to the canonical 1-10 rating. Any unmarshal error,
// missing rpevalue, or unknown key yields nil.
func sessionRPE(raw jx.Raw) *int {
	if len(raw) == 0 {
		return nil
	}
	var p struct {
		Rpevalue string `json:"rpevalue"`
	}
	if err := json.Unmarshal(raw, &p); err != nil || p.Rpevalue == "" {
		return nil
	}
	if v, ok := RPEKeyToNumber(p.Rpevalue); ok {
		return &v
	}
	return nil
}

// fillSessionFeelingAndSport sets the 1–5 feeling rating and, when the
// top-level sportId is null (the usual case), the first exercise's sport — then
// derives the sport category.
func fillSessionFeelingAndSport(out *SessionSummary, s *gen.SessionSummary) {
	if v, ok := s.Feeling.Get(); ok {
		out.Feeling = FeelingFromWire(v)
	}
	if out.SportID == nil {
		if id, ok := SessionSportID(s); ok {
			out.SportID = &id
		}
	}
	out.SportCategory = SportCategory(out.Name, derefInt(out.SportID))
}

// derefInt returns the pointed-to int, or 0 when the pointer is nil.
func derefInt(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

// ProgressSummary is the canonical shape for get_progress_summary, mapped from
// gen.ProgressViewSummary (whose total duration is a StandardDuration object and
// whose totals are float32 metres/kcal). The from/to range is supplied by the
// handler. The three breakdown lists are passed through as-is: their element
// shapes are only partly pinned in the spec, so the canonical layer normalises
// the reliable headline totals and leaves the breakdowns untouched (Pragmatic
// scope — deep normalisation of these is deferred).
type ProgressSummary struct {
	FromDate                 string  `json:"from_date,omitempty"`
	ToDate                   string  `json:"to_date,omitempty"`
	NumberOfSessions         int     `json:"number_of_sessions"`
	TotalDurationS           int     `json:"total_duration_s"`
	TotalDistanceM           float64 `json:"total_distance_m"`
	TotalKcal                float64 `json:"total_kcal"`
	TotalAscentM             float64 `json:"total_ascent_m,omitempty"`
	TotalDescentM            float64 `json:"total_descent_m,omitempty"`
	SportBreakdown           any     `json:"sport_breakdown,omitempty"`
	HeartRateZones           any     `json:"heart_rate_zones,omitempty"`
	TrainingBenefitBreakdown any     `json:"training_benefit_breakdown,omitempty"`
	// SportCategories maps each sport name appearing in the (raw) breakdown to
	// its UI category, so the progress app can colour bars without re-deriving
	// the classification client-side. Derived, not a normalisation of the raw
	// breakdown lists themselves (which stay pass-through by design).
	SportCategories map[string]string `json:"sport_categories,omitempty"`
}

// sportCategoriesFromBreakdown collects the UI sport category for every sport
// name across the (raw) breakdown lists, so the progress app can colour bars by
// category without re-deriving the classification client-side.
func sportCategoriesFromBreakdown(v gen.ProgressViewSummarySportDistributions) map[string]string {
	cats := map[string]string{}
	for _, list := range [][]gen.SportDistributionEntry{v.Distance, v.Duration, v.Sessions} {
		for _, e := range list {
			if name, ok := e.SportName.Get(); ok && name != "" {
				cats[name] = SportCategory(name, 0)
			}
		}
	}
	return cats
}

// FromWireProgressSummary maps gen.ProgressViewSummary plus the request date
// range to the canonical ProgressSummary.
func FromWireProgressSummary(p *gen.ProgressViewSummary, fromDate, toDate string) ProgressSummary {
	out := ProgressSummary{FromDate: fromDate, ToDate: toDate}
	if p == nil {
		return out
	}
	if v, ok := p.TotalTrainingSessionCount.Get(); ok {
		out.NumberOfSessions = v
	}
	if v, ok := p.TotalDuration.Get(); ok {
		out.TotalDurationS = MillisToSeconds(v.Millis)
	}
	if v, ok := p.TotalDistance.Get(); ok {
		out.TotalDistanceM = float64(v)
	}
	if v, ok := p.TotalCalories.Get(); ok {
		out.TotalKcal = float64(v)
	}
	if v, ok := p.TotalAscent.Get(); ok {
		out.TotalAscentM = float64(v)
	}
	if v, ok := p.TotalDescent.Get(); ok {
		out.TotalDescentM = float64(v)
	}
	if v, ok := p.SportDistributions.Get(); ok {
		out.SportBreakdown = v
		if cats := sportCategoriesFromBreakdown(v); len(cats) > 0 {
			out.SportCategories = cats
		}
	}
	if len(p.TotalHeartRateZoneList) > 0 {
		out.HeartRateZones = p.TotalHeartRateZoneList
	}
	if len(p.TrainingBenefitDistributionList) > 0 {
		out.TrainingBenefitBreakdown = p.TrainingBenefitDistributionList
	}
	return out
}

// WeekSummary is the canonical form of one gen.CalendarWeekSummary entry. The
// wire carries only a week number (no year), so WeekStart is resolved against
// the requested range. The 24/7 activity and sleep fields are left out: their
// units are not pinned in the spec.
type WeekSummary struct {
	Week             int     `json:"week"`
	WeekStart        string  `json:"week_start,omitempty"`
	NumberOfSessions int     `json:"number_of_sessions"`
	TotalDurationS   int     `json:"total_duration_s"`
	TotalDistanceM   float64 `json:"total_distance_m"`
	TotalKcal        int     `json:"total_kcal"`
	StepCount        int     `json:"step_count,omitempty"`
}

// FromWireWeekSummaries maps the week-summary entries for a [from, to] request.
// Each wire week number is matched to the ISO week (Monday start) inside the
// range to recover its year; WeekStart stays empty if none matches.
func FromWireWeekSummaries(items []gen.CalendarWeekSummary, from, to time.Time) []WeekSummary {
	starts := map[int]string{}
	monday := from.AddDate(0, 0, -((int(from.Weekday()) + 6) % 7))
	for d := monday; !d.After(to); d = d.AddDate(0, 0, 7) {
		_, wk := d.ISOWeek()
		if _, seen := starts[wk]; !seen {
			starts[wk] = d.Format("2006-01-02")
		}
	}
	out := make([]WeekSummary, 0, len(items))
	for _, w := range items {
		ws := WeekSummary{
			Week:             w.Week,
			WeekStart:        starts[w.Week],
			NumberOfSessions: w.TraininigSessionsCount,
			TotalDurationS:   MillisToSeconds(w.DurationMillis),
			TotalDistanceM:   w.Distance,
			TotalKcal:        w.Calories,
		}
		if v, ok := w.StepCount.Get(); ok {
			ws.StepCount = v
		}
		out = append(out, ws)
	}
	return out
}
