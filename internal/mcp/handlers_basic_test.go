package mcp

import (
	"encoding/json"
	"testing"
)

// currentUserFixture returns a full GET /api/account/users/current/user body with
// the given aerobic/anaerobic/HRmax JSON literals (e.g. "170", "null"). The
// shape mirrors the live capture in handlers_zones_test.go's currentUser; only
// those fields vary.
func currentUserFixture(aerobic, anaerobic, hrmax string) string {
	return `{"user":{"userName":"test@example.com","firstName":"Test","lastName":"User","nickName":null,"id":11111111,"pictureUrl":null,"country":"FR"},"localizationInfo":{"firstDayOfWeek":"MONDAY","measurementUnit":"METRIC","dateFormat":"DAY_MONTH_YEAR","dateSeparator":"HYPHEN","timeFormat":"TIMEFORMAT_24","timeFormatSeparator":"COLON","timeZone":"-02:00","flowLanguage":"fr","userAgentLanguage":"en"},"physicalInfo":{"birthday":[1995,11,2],"sex":"MALE","trainingBackground":"REGULAR","typicalDay":null,"weight":65.0,"height":183.0,"maximumHeartRate":` + hrmax + `,"restingHeartRate":null,"aerobicThreshold":` + aerobic + `,"anaerobicThreshold":` + anaerobic + `,"vo2Max":null,"metThreshold":null,"weeklyRecoveryTimeSum":null,"functionalThresholdPower":250,"speedCalibrationOffset":null,"sleepGoal":null,"maximumAerobicPower":403},"sportProfiles":[],"applicationRoles":[],"capabilities":[],"productCapabilities":[]}`
}

// TestGetUserInfoHandler_Thresholds pins the get_user_info contract for the
// physical HR thresholds: the data block keeps the identity fields and gains a
// "thresholds" object whose aerobic_bpm / anaerobic_bpm keys are always present —
// integers when set in Flow or derived from a positive maximumHeartRate (75% /
// 90%, rounded), real nulls when neither is available. The tool is read-only, so
// no non-GET request may leave the handler.
func TestGetUserInfoHandler_Thresholds(t *testing.T) {
	tests := []struct {
		name      string
		aerobic   string
		anaerobic string
		hrmax     string
		wantData  string
	}{
		{
			name:      "both thresholds set",
			aerobic:   "170",
			anaerobic: "160",
			hrmax:     "null",
			wantData:  `{"id":11111111,"email":"test@example.com","first_name":"Test","last_name":"User","country":"FR","thresholds":{"aerobic_bpm":170,"anaerobic_bpm":160}}`,
		},
		{
			name:      "both thresholds null",
			aerobic:   "null",
			anaerobic: "null",
			hrmax:     "null",
			wantData:  `{"id":11111111,"email":"test@example.com","first_name":"Test","last_name":"User","country":"FR","thresholds":{"aerobic_bpm":null,"anaerobic_bpm":null}}`,
		},
		{
			name:      "only aerobic set",
			aerobic:   "170",
			anaerobic: "null",
			hrmax:     "null",
			wantData:  `{"id":11111111,"email":"test@example.com","first_name":"Test","last_name":"User","country":"FR","thresholds":{"aerobic_bpm":170,"anaerobic_bpm":null}}`,
		},
		{
			name:      "both thresholds null with non-positive HRmax",
			aerobic:   "null",
			anaerobic: "null",
			hrmax:     "0",
			wantData:  `{"id":11111111,"email":"test@example.com","first_name":"Test","last_name":"User","country":"FR","thresholds":{"aerobic_bpm":null,"anaerobic_bpm":null}}`,
		},
		{
			name:      "both thresholds null with HRmax",
			aerobic:   "null",
			anaerobic: "null",
			hrmax:     "193",
			wantData:  `{"id":11111111,"email":"test@example.com","first_name":"Test","last_name":"User","country":"FR","thresholds":{"aerobic_bpm":145,"anaerobic_bpm":174}}`,
		},
		{
			name:      "stored values win over HRmax",
			aerobic:   "170",
			anaerobic: "160",
			hrmax:     "193",
			wantData:  `{"id":11111111,"email":"test@example.com","first_name":"Test","last_name":"User","country":"FR","thresholds":{"aerobic_bpm":170,"anaerobic_bpm":160}}`,
		},
		{
			name:      "partial fallback from HRmax",
			aerobic:   "170",
			anaerobic: "null",
			hrmax:     "193",
			wantData:  `{"id":11111111,"email":"test@example.com","first_name":"Test","last_name":"User","country":"FR","thresholds":{"aerobic_bpm":170,"anaerobic_bpm":174}}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ff := newFakeFlow(t)
			ff.on("GET", "/api/account/users/current/user", 200, "application/json",
				currentUserFixture(tc.aerobic, tc.anaerobic, tc.hrmax))
			res := callTool(t, GetUserInfoHandler(ff.client()), map[string]any{})
			if res.IsError {
				t.Fatalf("error: %s", resultText(res))
			}
			payload := widgetPayload(t, res, "user_info")
			b, _ := json.Marshal(payload["data"])
			assertJSONEqual(t, string(b), tc.wantData)
			if writes := ff.writes(); len(writes) != 0 {
				t.Fatalf("read-only tool must send no writes, got %+v", writes)
			}
		})
	}
}
