package convert

import (
	"testing"
	"time"

	"github.com/lmgarret/polar-flow-mcp/internal/flow/gen"
)

func wakeState(state, offset int) gen.SleepNightSleepWakeStatesItem {
	return gen.SleepNightSleepWakeStatesItem{SleepWakeState: gen.NewOptInt(state), OffsetFromStart: gen.NewOptInt(offset)}
}

// A night from a device without Sleep Plus Stages (no cycles, no REM/light
// states): state 3 is plain sleep, not deep, and there are no stage totals —
// as in Flow's sleep report.
func TestFromWireSleepNight_WithoutStages(t *testing.T) {
	n := gen.SleepNight{
		Date:           time.Date(2026, 9, 29, 0, 0, 0, 0, time.UTC),
		SleepStartTime: "2026-09-28T23:30:00",
		SleepEndTime:   "2026-09-29T06:30:00",
		SleepWakeStates: []gen.SleepNightSleepWakeStatesItem{
			wakeState(3, 0), wakeState(0, 7200), wakeState(3, 7500),
		},
	}
	got, ok := FromWireSleepNight(n)
	if !ok {
		t.Fatal("night did not parse")
	}
	if got.Stages != nil || got.Score != nil || got.SleepS != 7*3600 || got.InterruptionsS != 300 {
		t.Fatalf("night = %+v", got)
	}
	want := []SleepSegment{{StageSleep, 0, 7200, false}, {StageWake, 7200, 7500, false}, {StageSleep, 7500, 25200, false}}
	if len(got.Hypnogram) != len(want) {
		t.Fatalf("hypnogram = %+v", got.Hypnogram)
	}
	for i := range want {
		if got.Hypnogram[i] != want[i] {
			t.Fatalf("segment %d = %+v, want %+v", i, got.Hypnogram[i], want[i])
		}
	}
}

func TestFromWireSleepNight_UnparseableTimes(t *testing.T) {
	if _, ok := FromWireSleepNight(gen.SleepNight{SleepStartTime: "yesterday", SleepEndTime: "today"}); ok {
		t.Fatal("expected the night to be skipped")
	}
}

// Bedtimes straddling midnight average around midnight, not noon.
func TestAverageSleep_BedtimeAcrossMidnight(t *testing.T) {
	avg := AverageSleep([]SleepNight{
		{FellAsleep: "2026-09-28T23:30:00", WokeUp: "2026-09-29T07:00:00", SleepS: 27000},
		{FellAsleep: "2026-09-30T00:30:00", WokeUp: "2026-09-30T07:30:00", SleepS: 25200},
	})
	if *avg.FellAsleep != "00:00" || *avg.WokeUp != "07:15" || *avg.SleepS != 26100 || avg.Score != nil {
		t.Fatalf("averages = %+v", avg)
	}
}

// The Sleep status thresholds are the Flow web UI's exact comparisons, so the
// boundary values themselves matter.
func TestSleepStatus(t *testing.T) {
	cases := []struct {
		diff float64
		want string
	}{
		{-10.01, "much_below_usual"},
		{-10, "much_below_usual"},
		{-3.34, "below_usual"},
		{-3.33, "usual"},
		{0, "usual"},
		{3.32, "usual"},
		{3.33, "above_usual"},
		{10, "above_usual"},
		{10.01, "much_above_usual"},
	}
	for _, tc := range cases {
		if got := sleepStatus(tc.diff); got != tc.want {
			t.Errorf("sleepStatus(%v) = %s, want %s", tc.diff, got, tc.want)
		}
	}
}

func scoredNight(day time.Time, score float64) gen.SleepNight {
	return gen.SleepNight{
		Date:           day,
		SleepStartTime: "2026-01-01T23:00:00",
		SleepEndTime:   "2026-01-02T07:00:00",
		SleepScore:     gen.NewOptNilFloat64(score),
	}
}

func nullScoreNight(day time.Time) gen.SleepNight {
	n := gen.SleepNight{
		Date:           day,
		SleepStartTime: "2026-01-01T23:00:00",
		SleepEndTime:   "2026-01-02T07:00:00",
	}
	n.SleepScore.SetToNull()
	return n
}

// The baseline and the difference come from the raw scores, not the
// display-rounded Score: 27 nights at 71 then 74.3407 give 74.3407 − 71 =
// 3.3407 → above_usual, while the rounded 74.3 would read usual.
//
//nolint:gocyclo // one sequential scenario
func TestFromWireSleepNights_RawScoreRegression(t *testing.T) {
	wire := make([]gen.SleepNight, 0, 28)
	for d := 1; d <= 27; d++ {
		wire = append(wire, scoredNight(time.Date(2026, 11, d, 0, 0, 0, 0, time.UTC), 71))
	}
	// Current night first on the wire: the conversion must sort ascending.
	cur := scoredNight(time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC), 74.3407)
	nights := FromWireSleepNights(append([]gen.SleepNight{cur}, wire...))
	if len(nights) != 28 || nights[0].Date != "2026-11-01" || nights[27].Date != "2026-11-28" {
		t.Fatalf("nights = %d, %s..%s, want 28 sorted 2026-11-01..2026-11-28",
			len(nights), nights[0].Date, nights[27].Date)
	}
	got := nights[27]
	if got.Score == nil || *got.Score != 74.3 {
		t.Fatalf("display score = %v, want the rounded 74.3", got.Score)
	}
	// (27 × 71 + 74.3407) / 28 = 71.12 → rounds to 71.
	if got.Score28dAvg == nil || *got.Score28dAvg != 71 {
		t.Fatalf("baseline = %v, want 71", got.Score28dAvg)
	}
	if got.Score28dDiff == nil || *got.Score28dDiff != 3.34 {
		t.Fatalf("diff = %v, want 3.34", got.Score28dDiff)
	}
	if got.SleepStatus == nil || *got.SleepStatus != "above_usual" {
		t.Fatalf("status = %v, want above_usual", got.SleepStatus)
	}
	// The first history night's window holds only itself: avg 71, diff 0.
	first := nights[0]
	if first.Score28dAvg == nil || *first.Score28dAvg != 71 ||
		first.Score28dDiff == nil || *first.Score28dDiff != 0 ||
		first.SleepStatus == nil || *first.SleepStatus != "usual" {
		t.Fatalf("history night = %+v", first)
	}
}

// Nights dated more than 27 calendar days before the current night leave its
// window; the night exactly 27 days back is still in.
func TestFromWireSleepNights_WindowEviction(t *testing.T) {
	wire := []gen.SleepNight{
		scoredNight(time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC), 50), // 28 days back: evicted
		scoredNight(time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC), 60),  // exactly 27 days back
		scoredNight(time.Date(2026, 11, 15, 0, 0, 0, 0, time.UTC), 70),
		scoredNight(time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC), 80),
	}
	nights := FromWireSleepNights(wire)
	got := nights[3]
	// Window [2026-11-01, 2026-11-28]: (60 + 70 + 80) / 3 = 70.
	if got.Score28dAvg == nil || *got.Score28dAvg != 70 {
		t.Fatalf("baseline = %v, want 70 (eviction must drop 2026-10-31 and keep 2026-11-01)", got.Score28dAvg)
	}
	if got.Score28dDiff == nil || *got.Score28dDiff != 10 {
		t.Fatalf("diff = %v, want 10", got.Score28dDiff)
	}
	if got.SleepStatus == nil || *got.SleepStatus != "above_usual" {
		t.Fatalf("status = %v, want above_usual", got.SleepStatus)
	}
}

// Null and zero scores are "no score": they never enter the baseline, get no
// diff or status of their own, and a window without any scored night leaves
// everything null.
func TestFromWireSleepNights_UnscoredNights(t *testing.T) {
	wire := []gen.SleepNight{
		scoredNight(time.Date(2026, 11, 20, 0, 0, 0, 0, time.UTC), 71),
		nullScoreNight(time.Date(2026, 11, 21, 0, 0, 0, 0, time.UTC)),
		scoredNight(time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC), 0),
	}
	nights := FromWireSleepNights(wire)
	for i, n := range nights[1:] {
		if n.Score != nil || n.Score28dDiff != nil || n.SleepStatus != nil {
			t.Fatalf("night %d (%s) must have no score, diff or status: %+v", i+1, n.Date, n)
		}
		// The scored night of 2026-11-20 is in both windows: baseline 71.
		if n.Score28dAvg == nil || *n.Score28dAvg != 71 {
			t.Fatalf("night %d baseline = %v, want 71", i+1, n.Score28dAvg)
		}
	}
	if nights[2].Score28dDiff != nil || nights[2].SleepStatus != nil {
		t.Fatalf("zero score is no score: %+v", nights[2])
	}
	solo := FromWireSleepNights([]gen.SleepNight{nullScoreNight(time.Date(2026, 11, 25, 0, 0, 0, 0, time.UTC))})
	if solo[0].Score28dAvg != nil || solo[0].Score28dDiff != nil || solo[0].SleepStatus != nil {
		t.Fatalf("window without a scored night must stay null: %+v", solo[0])
	}
}

// The baseline averages like JS Math.round: 71.5 rounds up to 72.
func TestFromWireSleepNights_RoundsBaselineToInteger(t *testing.T) {
	wire := []gen.SleepNight{
		scoredNight(time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC), 71),
		scoredNight(time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC), 72),
	}
	nights := FromWireSleepNights(wire)
	if nights[1].Score28dAvg == nil || *nights[1].Score28dAvg != 72 {
		t.Fatalf("baseline = %v, want 72 ((71 + 72) / 2 rounded)", nights[1].Score28dAvg)
	}
}

// Unparseable nights are skipped entirely — including from other nights'
// baselines.
func TestFromWireSleepNights_SkipsUnparseableNights(t *testing.T) {
	bad := scoredNight(time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC), 100)
	bad.SleepStartTime = "yesterday"
	wire := []gen.SleepNight{
		scoredNight(time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC), 70),
		bad,
		scoredNight(time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC), 80),
	}
	nights := FromWireSleepNights(wire)
	if len(nights) != 2 {
		t.Fatalf("nights = %d, want 2 (unparseable skipped)", len(nights))
	}
	// Window for 2026-11-29 = {2026-11-27: 70, 2026-11-29: 80} → avg 75.
	got := nights[1]
	if got.Score28dAvg == nil || *got.Score28dAvg != 75 ||
		got.Score28dDiff == nil || *got.Score28dDiff != 5 ||
		got.SleepStatus == nil || *got.SleepStatus != "above_usual" {
		t.Fatalf("night after the skipped one = %+v", got)
	}
}
