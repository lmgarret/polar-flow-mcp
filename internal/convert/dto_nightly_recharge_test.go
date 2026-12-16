package convert

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/lmgarret/polar-flow-mcp/internal/flow/gen"
)

//nolint:gocyclo // one sequential scenario
func TestFromWireNightlyRechargeDay_Full(t *testing.T) {
	wire := gen.NightlyRecoveryDay{
		Date:                            time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC),
		Rri:                             gen.NewOptNilFloat64(1024.5),
		Rri28dayAverage:                 gen.NewOptNilFloat64(1000.25),
		Rmssd:                           gen.NewOptNilFloat64(42.5),
		Rmssd28dayAverage:               gen.NewOptNilFloat64(40.75),
		RespirationInterval:             gen.NewOptNilFloat64(3500.5),
		RespirationInterval28dayAverage: gen.NewOptNilFloat64(3450.25),
		RecoveryIndicator:               gen.NewOptNilInt(3),
		AnsStatus:                       gen.NewOptNilFloat64(0.25),
		AnsRate:                         gen.NewOptNilInt(-2),
	}
	got := FromWireNightlyRechargeDay(wire)
	if got.Date != "2026-11-16" {
		t.Fatalf("date = %q", got.Date)
	}
	if got.RriMS == nil || *got.RriMS != 1024.5 ||
		got.Rri28dAvgMS == nil || *got.Rri28dAvgMS != 1000.25 ||
		got.RmssdMS == nil || *got.RmssdMS != 42.5 ||
		got.Rmssd28dAvgMS == nil || *got.Rmssd28dAvgMS != 40.75 ||
		got.RespirationIntervalMS == nil || *got.RespirationIntervalMS != 3500.5 ||
		got.RespirationInterval28dAvgMS == nil || *got.RespirationInterval28dAvgMS != 3450.25 ||
		got.RecoveryIndicator == nil || *got.RecoveryIndicator != 3 ||
		got.AnsStatus == nil || *got.AnsStatus != 0.25 ||
		got.AnsRate == nil || *got.AnsRate != -2 {
		t.Fatalf("day = %+v", got)
	}
	if got.RecoveryStatus == nil || *got.RecoveryStatus != "compromised" {
		t.Fatalf("recovery_status = %v, want compromised", got.RecoveryStatus)
	}
	if got.AnsChargeStatus == nil || *got.AnsChargeStatus != "usual" {
		t.Fatalf("ans_charge_status = %v, want usual (0.25 < 2)", got.AnsChargeStatus)
	}
	if got.SleepStatus != nil {
		t.Fatalf("sleep_status = %v, want nil (filled from the sleep report)", got.SleepStatus)
	}
}

//nolint:gocyclo // one sequential scenario
func TestFromWireNightlyRechargeDay_MissingFields(t *testing.T) {
	wire := gen.NightlyRecoveryDay{
		Date: time.Date(2026, 11, 17, 0, 0, 0, 0, time.FixedZone("CET", 3600)),
	}
	got := FromWireNightlyRechargeDay(wire)
	if got.RriMS != nil || got.Rri28dAvgMS != nil || got.RmssdMS != nil ||
		got.Rmssd28dAvgMS != nil || got.RespirationIntervalMS != nil ||
		got.RespirationInterval28dAvgMS != nil || got.RecoveryIndicator != nil ||
		got.RecoveryStatus != nil || got.AnsStatus != nil || got.AnsRate != nil ||
		got.AnsChargeStatus != nil || got.SleepStatus != nil {
		t.Fatalf("day = %+v", got)
	}
	if got.Date != "2026-11-17" {
		t.Fatalf("date = %q", got.Date)
	}
	raw, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"date":"2026-11-17","rri_ms":null,"rri_28d_avg_ms":null,"rmssd_ms":null,"rmssd_28d_avg_ms":null,"respiration_interval_ms":null,"respiration_interval_28d_avg_ms":null,"recovery_indicator":null,"recovery_status":null,"ans_status":null,"ans_rate":null,"ans_charge_status":null,"sleep_status":null}`
	if string(raw) != want {
		t.Fatalf("json = %s, want %s", raw, want)
	}
}

// The recovery indicator 1..6 maps to the six canonical status labels of
// Flow's status chart; anything else stays null.
func TestFromWireNightlyRechargeDay_RecoveryStatus(t *testing.T) {
	cases := []struct {
		indicator int
		want      string
	}{
		{1, "very_poor"}, {2, "poor"}, {3, "compromised"},
		{4, "ok"}, {5, "good"}, {6, "very_good"},
	}
	for _, tc := range cases {
		day := FromWireNightlyRechargeDay(gen.NightlyRecoveryDay{
			Date:              time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC),
			RecoveryIndicator: gen.NewOptNilInt(tc.indicator),
		})
		if day.RecoveryStatus == nil || *day.RecoveryStatus != tc.want {
			t.Errorf("indicator %d → %v, want %s", tc.indicator, day.RecoveryStatus, tc.want)
		}
	}
	for _, bad := range []int{-1, 0, 7} {
		day := FromWireNightlyRechargeDay(gen.NightlyRecoveryDay{
			Date:              time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC),
			RecoveryIndicator: gen.NewOptNilInt(bad),
		})
		if day.RecoveryStatus != nil {
			t.Errorf("indicator %d → %v, want nil", bad, day.RecoveryStatus)
		}
	}
}

// The ANS charge status uses Flow's chart thresholds: < -6, < -2, < 2, < 6,
// otherwise much_above_usual; a null ans_status leaves it null.
func TestFromWireNightlyRechargeDay_AnsChargeStatus(t *testing.T) {
	cases := []struct {
		ans  float64
		want string
	}{
		{-6.01, "much_below_usual"},
		{-6, "below_usual"},
		{-2.01, "below_usual"},
		{-2, "usual"},
		{0, "usual"},
		{2, "above_usual"},
		{6, "much_above_usual"},
	}
	for _, tc := range cases {
		day := FromWireNightlyRechargeDay(gen.NightlyRecoveryDay{
			Date:      time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC),
			AnsStatus: gen.NewOptNilFloat64(tc.ans),
		})
		if day.AnsChargeStatus == nil || *day.AnsChargeStatus != tc.want {
			t.Errorf("ans %v → %v, want %s", tc.ans, day.AnsChargeStatus, tc.want)
		}
	}
}
