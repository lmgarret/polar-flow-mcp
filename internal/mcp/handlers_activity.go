package mcp

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	mcpgo "github.com/mark3labs/mcp-go/mcp"

	"github.com/lmgarret/polar-flow-mcp/internal/convert"
	"github.com/lmgarret/polar-flow-mcp/internal/flow"
	"github.com/lmgarret/polar-flow-mcp/internal/flow/gen"
)

// Ranges the read tools accept. Activity is fetched four days per request, so
// its cap keeps a call to 8 requests; sleep is one or two requests of ≤ 365
// days (27 extra days of history for the 28-day score baseline).
const (
	maxActivityDays = 31
	// Intraday samples per series: Flow downsamples to this many points —
	// 10-minute resolution over a day. Sent on every call, even when the
	// samples are dropped (multi-day ranges): on a real account, calls with
	// maxSampleCount 1 failed with a 500 "Failed to load activity timeline
	// data" while single-day calls with 144 worked (2026-10-01). The web UI
	// always sends 200.
	activitySampleCount = 144
)

// dateRangeArgs reads from_date / to_date (defaults: the last defDays days
// through today) and checks order and span.
func dateRangeArgs(req mcpgo.CallToolRequest, defDays, maxDays int) (time.Time, time.Time, error) {
	today := time.Now()
	today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	from, to, err := parseFromTo(req, today.AddDate(0, 0, -(defDays-1)), today)
	if err != nil {
		return from, to, err
	}
	if to.Before(from) {
		return from, to, fmt.Errorf("from_date %s is after to_date %s", from.Format(isoDate), to.Format(isoDate))
	}
	if days := int(to.Sub(from).Hours()/24) + 1; days > maxDays {
		return from, to, fmt.Errorf("the range is %d days; at most %d are allowed", days, maxDays)
	}
	return from, to, nil
}

// GetDailyActivityHandler returns 24/7 activity per day over a date range.
func GetDailyActivityHandler(fc *flow.Client) toolHandler {
	return func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		from, to, err := dateRangeArgs(req, 7, maxActivityDays)
		if err != nil {
			return mcpgo.NewToolResultError(err.Error()), nil
		}
		single := from.Equal(to)
		days, err := fetchActivity(ctx, fc, from, to, single)
		if err != nil {
			return mcpgo.NewToolResultError(err.Error()), nil
		}
		out := make([]convert.DailyActivity, 0, len(days))
		for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
			key := d.Format(isoDate)
			day, ok := days[key]
			if !ok {
				day = convert.DailyActivity{Date: key}
			}
			out = append(out, day)
		}
		summary := convert.SummarizeActivity(out)
		payload := map[string]any{
			"type":      "daily_activity",
			"from_date": from.Format(isoDate),
			"to_date":   to.Format(isoDate),
			"days":      out,
			"summary":   summary,
		}
		return widgetResultText(activityText(out, summary), payload), nil
	}
}

// activityFetchConcurrency bounds the parallel loadFour requests. A 31-day
// range needs 8 of them; one after the other they were slow enough that an MCP
// client's call failed once (seen live 2026-10-02).
const activityFetchConcurrency = 4

// fetchActivity loads the days in [from, to], keyed by YYYY-MM-DD.
// loadFour(D) answers [D-2, D+1], so the windows are D = from+2, +4, … until
// one reaches to; they are fetched in parallel.
func fetchActivity(ctx context.Context, fc *flow.Client, from, to time.Time, withSamples bool) (map[string]convert.DailyActivity, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var (
		mu       sync.Mutex
		wg       sync.WaitGroup
		firstErr error
		days     = map[string]convert.DailyActivity{}
		slots    = make(chan struct{}, activityFetchConcurrency)
	)
	for d := from.AddDate(0, 0, 2); !d.AddDate(0, 0, -2).After(to); d = d.AddDate(0, 0, 4) {
		wg.Add(1)
		go func(d time.Time) {
			defer wg.Done()
			slots <- struct{}{}
			defer func() { <-slots }()
			byDate, err := fc.ActivityTimelineFour(ctx, d, activitySampleCount)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				if firstErr == nil {
					firstErr = err
					cancel()
				}
				return
			}
			for key, day := range byDate {
				date, perr := time.Parse(isoDate, key)
				if perr != nil || date.Before(from) || date.After(to) {
					continue
				}
				days[key] = convert.FromWireActivityDay(date, day, withSamples)
			}
		}(d)
	}
	wg.Wait()
	return days, firstErr
}

func activityText(days []convert.DailyActivity, s convert.ActivitySummary) string {
	if s.DaysWithData == 0 {
		return fmt.Sprintf("No activity data between %s and %s. 24/7 activity comes from a Polar "+
			"device synced to Flow; this account has none for these days.", days[0].Date, days[len(days)-1].Date)
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Activity %s – %s: %d of %d days with data, %d steps in total.\n",
		days[0].Date, days[len(days)-1].Date, s.DaysWithData, len(days), s.TotalSteps)
	for _, d := range days {
		if !d.HasData {
			fmt.Fprintf(&b, "%s: no data\n", d.Date)
			continue
		}
		fmt.Fprintf(&b, "%s: %d steps, active %s, %d kcal", d.Date, deref(d.Steps),
			convert.HumanDuration(deref(d.ActiveTimeS)), deref(d.KCal))
		if d.GoalPct != nil {
			fmt.Fprintf(&b, ", goal %.0f%%", *d.GoalPct)
		}
		if d.SleepS != nil && *d.SleepS > 0 {
			fmt.Fprintf(&b, ", slept %s", convert.HumanDuration(*d.SleepS))
		}
		if hr := d.HeartRate; hr != nil && hr.NightMinBPM != nil {
			fmt.Fprintf(&b, ", night low HR %d bpm", *hr.NightMinBPM)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// GetSleepHandler returns recorded nights over a date range.
func GetSleepHandler(fc *flow.Client) toolHandler {
	return func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		from, to, err := dateRangeArgs(req, 14, flow.SleepMaxRangeDays)
		if err != nil {
			return mcpgo.NewToolResultError(err.Error()), nil
		}
		nights, err := fetchSleepNightsWithStatus(ctx, fc, from, to)
		if err != nil {
			return mcpgo.NewToolResultError(err.Error()), nil
		}
		avg := convert.AverageSleep(nights)
		payload := map[string]any{
			"type":      "sleep_report",
			"from_date": from.Format(isoDate),
			"to_date":   to.Format(isoDate),
			"nights":    nights,
			"averages":  avg,
		}
		return widgetResultText(sleepText(from, to, nights, avg), payload), nil
	}
}

func sleepText(from, to time.Time, nights []convert.SleepNight, avg convert.SleepAverages) string {
	if len(nights) == 0 {
		return fmt.Sprintf("No sleep recorded between %s and %s. Sleep tracking needs a Polar device "+
			"with sleep tracking, synced to Flow.", from.Format(isoDate), to.Format(isoDate))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Sleep %s – %s: %d nights, average %s asleep", from.Format(isoDate), to.Format(isoDate),
		avg.Nights, convert.HumanDuration(deref(avg.SleepS)))
	if avg.Score != nil {
		fmt.Fprintf(&b, ", score %.0f", *avg.Score)
	}
	b.WriteString(".\n")
	for _, n := range nights {
		fmt.Fprintf(&b, "%s: %s → %s, %s asleep", n.Date, n.FellAsleep[11:16], n.WokeUp[11:16], convert.HumanDuration(n.SleepS))
		if n.Score != nil {
			fmt.Fprintf(&b, ", score %.0f", *n.Score)
		}
		if n.SleepStatus != nil {
			fmt.Fprintf(&b, ", sleep status %s", statusLabel(*n.SleepStatus))
			if n.Score28dAvg != nil && n.Score28dDiff != nil {
				fmt.Fprintf(&b, " (28d avg %d, %+.1f)", *n.Score28dAvg, *n.Score28dDiff)
			}
		}
		if st := n.Stages; st != nil {
			fmt.Fprintf(&b, " (light %s, deep %s, REM %s)", convert.HumanDuration(st.LightS),
				convert.HumanDuration(st.DeepS), convert.HumanDuration(st.REMS))
		}
		b.WriteString("\n")
	}
	return b.String()
}

// GetNightlyRechargeHandler returns Nightly Recharge records over a date range.
func GetNightlyRechargeHandler(fc *flow.Client) toolHandler {
	return func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		from, to, err := dateRangeArgs(req, 14, flow.NightlyRecoveryRangeMaxDays)
		if err != nil {
			return mcpgo.NewToolResultError(err.Error()), nil
		}
		wire, err := fc.NightlyRecovery(ctx, from, to)
		if err != nil {
			return mcpgo.NewToolResultError(err.Error()), nil
		}
		days := make([]convert.NightlyRechargeDay, 0, len(wire))
		for _, d := range wire {
			days = append(days, convert.FromWireNightlyRechargeDay(d))
		}
		sort.Slice(days, func(i, j int) bool { return days[i].Date < days[j].Date })
		if len(days) > 0 {
			nights, err := fetchSleepNightsWithStatus(ctx, fc, from, to)
			if err != nil {
				return mcpgo.NewToolResultError(err.Error()), nil
			}
			byDate := make(map[string]string, len(nights))
			for _, n := range nights {
				if n.SleepStatus != nil {
					byDate[n.Date] = *n.SleepStatus
				}
			}
			for i := range days {
				if s, ok := byDate[days[i].Date]; ok {
					days[i].SleepStatus = &s
				}
			}
		}
		payload := map[string]any{
			"type":      "nightly_recharge",
			"from_date": from.Format(isoDate),
			"to_date":   to.Format(isoDate),
			"days":      days,
		}
		return widgetResultText(nightlyRechargeText(from, to, days), payload), nil
	}
}

// fetchSleepNightsWithStatus loads the sleep report with 27 extra days of
// history so Flow's 28-day rolling score baseline can be computed, and returns
// the converted nights whose wake-up date lies in [from, to]. A range that
// would exceed the 365-day sleep-report cap is fetched as two calls (history,
// then the requested range).
func fetchSleepNightsWithStatus(ctx context.Context, fc *flow.Client, from, to time.Time) ([]convert.SleepNight, error) {
	historyFrom := from.AddDate(0, 0, -27)
	var wire []gen.SleepNight
	if to.Sub(historyFrom) <= time.Duration(flow.SleepMaxRangeDays)*24*time.Hour {
		nights, err := fc.SleepNights(ctx, historyFrom, to)
		if err != nil {
			return nil, err
		}
		wire = nights
	} else {
		history, err := fc.SleepNights(ctx, historyFrom, from.AddDate(0, 0, -1))
		if err != nil {
			return nil, err
		}
		current, err := fc.SleepNights(ctx, from, to)
		if err != nil {
			return nil, err
		}
		wire = append(history, current...)
	}
	nights := convert.FromWireSleepNights(wire)
	fromKey, toKey := from.Format(isoDate), to.Format(isoDate)
	out := make([]convert.SleepNight, 0, len(nights))
	for _, n := range nights {
		if n.Date >= fromKey && n.Date <= toKey {
			out = append(out, n)
		}
	}
	return out, nil
}

func nightlyRechargeText(from, to time.Time, days []convert.NightlyRechargeDay) string {
	if len(days) == 0 {
		return fmt.Sprintf("No nightly recovery recorded between %s and %s. Nightly recharge needs a "+
			"Polar device with nightly recovery support, synced to Flow.", from.Format(isoDate), to.Format(isoDate))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Nightly recharge %s – %s: %d nights.\n", from.Format(isoDate), to.Format(isoDate), len(days))
	for _, d := range days {
		fmt.Fprintf(&b, "%s:", d.Date)
		wrote := false
		if d.RecoveryIndicator != nil {
			fmt.Fprintf(&b, " recovery indicator %d", *d.RecoveryIndicator)
			if d.RecoveryStatus != nil {
				fmt.Fprintf(&b, " (%s)", statusLabel(*d.RecoveryStatus))
			}
			wrote = true
		}
		if d.AnsRate != nil {
			fmt.Fprintf(&b, " ANS rate %d", *d.AnsRate)
			wrote = true
		}
		if d.AnsStatus != nil {
			fmt.Fprintf(&b, " ANS status %g", *d.AnsStatus)
			if d.AnsChargeStatus != nil {
				fmt.Fprintf(&b, " (%s)", statusLabel(*d.AnsChargeStatus))
			}
			wrote = true
		}
		for _, m := range []struct {
			label string
			value *float64
			avg   *float64
		}{
			{"RRI", d.RriMS, d.Rri28dAvgMS},
			{"RMSSD", d.RmssdMS, d.Rmssd28dAvgMS},
			{"respiration", d.RespirationIntervalMS, d.RespirationInterval28dAvgMS},
		} {
			if m.value == nil && m.avg == nil {
				continue
			}
			fmt.Fprintf(&b, " %s", m.label)
			if m.value != nil {
				fmt.Fprintf(&b, " %g ms", *m.value)
			}
			if m.avg != nil {
				fmt.Fprintf(&b, " (28d avg %g ms)", *m.avg)
			}
			wrote = true
		}
		if d.SleepStatus != nil {
			fmt.Fprintf(&b, ", sleep status %s", statusLabel(*d.SleepStatus))
			wrote = true
		}
		if !wrote {
			b.WriteString(" no metrics")
		}
		b.WriteString("\n")
	}
	return b.String()
}

// statusLabel renders a canonical snake_case status for the text summary.
func statusLabel(s string) string {
	return strings.ReplaceAll(s, "_", " ")
}

func deref(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}
