package convert

import "github.com/lmgarret/polar-flow-mcp/internal/flow/gen"

// NightlyRechargeDay is one night of /api/nightly-recovery. RriMS, RmssdMS,
// RespirationIntervalMS and their 28-day averages are milliseconds;
// RecoveryIndicator and AnsRate are indices/scores; AnsStatus is dimensionless.
type NightlyRechargeDay struct {
	Date                        string   `json:"date"`
	RriMS                       *float64 `json:"rri_ms"`
	Rri28dAvgMS                 *float64 `json:"rri_28d_avg_ms"`
	RmssdMS                     *float64 `json:"rmssd_ms"`
	Rmssd28dAvgMS               *float64 `json:"rmssd_28d_avg_ms"`
	RespirationIntervalMS       *float64 `json:"respiration_interval_ms"`
	RespirationInterval28dAvgMS *float64 `json:"respiration_interval_28d_avg_ms"`
	RecoveryIndicator           *int     `json:"recovery_indicator"`
	RecoveryStatus              *string  `json:"recovery_status"`
	AnsStatus                   *float64 `json:"ans_status"`
	AnsRate                     *int     `json:"ans_rate"`
	AnsChargeStatus             *string  `json:"ans_charge_status"`
	// SleepStatus is the Sleep status for the night, filled from the sleep
	// report by the caller; Flow's nightly recovery endpoint has none.
	SleepStatus *string `json:"sleep_status"`
}

// recoveryStatus maps the Nightly Recovery Indicator 1..6 to its canonical
// status label (Flow's status chart); other indicators have no status.
func recoveryStatus(v int) *string {
	var s string
	switch v {
	case 1:
		s = "very_poor"
	case 2:
		s = "poor"
	case 3:
		s = "compromised"
	case 4:
		s = "ok"
	case 5:
		s = "good"
	case 6:
		s = "very_good"
	default:
		return nil
	}
	return &s
}

// ansChargeStatus classifies an ANS status value with the thresholds of
// Flow's charge-status chart.
func ansChargeStatus(v float64) string {
	switch {
	case v < -6:
		return "much_below_usual"
	case v < -2:
		return "below_usual"
	case v < 2:
		return "usual"
	case v < 6:
		return "above_usual"
	default:
		return "much_above_usual"
	}
}

// FromWireNightlyRechargeDay maps one daily record, keeping absent or null
// numeric fields as nil pointers.
func FromWireNightlyRechargeDay(d gen.NightlyRecoveryDay) NightlyRechargeDay {
	out := NightlyRechargeDay{Date: d.Date.Format(ISODate)}
	if v, ok := d.Rri.Get(); ok {
		out.RriMS = &v
	}
	if v, ok := d.Rri28dayAverage.Get(); ok {
		out.Rri28dAvgMS = &v
	}
	if v, ok := d.Rmssd.Get(); ok {
		out.RmssdMS = &v
	}
	if v, ok := d.Rmssd28dayAverage.Get(); ok {
		out.Rmssd28dAvgMS = &v
	}
	if v, ok := d.RespirationInterval.Get(); ok {
		out.RespirationIntervalMS = &v
	}
	if v, ok := d.RespirationInterval28dayAverage.Get(); ok {
		out.RespirationInterval28dAvgMS = &v
	}
	if v, ok := d.RecoveryIndicator.Get(); ok {
		out.RecoveryIndicator = &v
		out.RecoveryStatus = recoveryStatus(v)
	}
	if v, ok := d.AnsStatus.Get(); ok {
		out.AnsStatus = &v
		s := ansChargeStatus(v)
		out.AnsChargeStatus = &s
	}
	if v, ok := d.AnsRate.Get(); ok {
		out.AnsRate = &v
	}
	return out
}
