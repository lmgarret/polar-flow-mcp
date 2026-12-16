package flow

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-faster/jx"
	"github.com/lmgarret/polar-flow-mcp/internal/flow/gen"
)

// TestCalendarEventDecodeNullDescription guards the regression where the
// getCalendarEvents response failed to decode with:
//
//	decode CalendarEvent: decode field "description": unexpected byte 110 'n'
//
// EXERCISE (recorded-session) events send `description: null`, so the field
// must be nullable — decoding a null must succeed and read back as a null
// OptNilString, not error.
func TestCalendarEventDecodeNullDescription(t *testing.T) {
	const body = `{"type":"EXERCISE","title":"Morning Run","description":null}`

	var ev gen.CalendarEvent
	if err := ev.Decode(jx.DecodeStr(body)); err != nil {
		t.Fatalf("decode CalendarEvent with null description: %v", err)
	}

	d := ev.GetDescription()
	if !d.Set {
		t.Fatalf("Description.Set = false, want true (field was present)")
	}
	if !d.Null {
		t.Fatalf("Description.Null = false, want true (value was null)")
	}
}

func TestFormatValidationError(t *testing.T) {
	tests := []struct {
		name string
		in   *gen.ValidationError
		want string
	}{
		{
			name: "nil",
			in:   nil,
			want: "validation rejected (no detail in response body)",
		},
		{
			name: "empty",
			in:   &gen.ValidationError{},
			want: "validation rejected (no detail in response body)",
		},
		{
			name: "single field",
			in:   &gen.ValidationError{"time": {"error.trainingTarget.twoTargetsForSameTime"}},
			want: "validation rejected — time: error.trainingTarget.twoTargetsForSameTime",
		},
		{
			name: "multiple fields sorted",
			in:   &gen.ValidationError{"time": {"error.b"}, "name": {"error.a", "error.c"}},
			want: "validation rejected — name: error.a, error.c; time: error.b",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := formatValidationError(tt.in); got != tt.want {
				t.Fatalf("formatValidationError() = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestFormatValidationErrorNameContentFilterHint guards that a rejection on the
// trainingSessionTarget.name field (Polar's server-side content filter) is
// annotated with an actionable reword/prefix hint — the raw localized body is
// otherwise opaque about how to recover. See the name-filter note in
// internal/flow/openapi.yaml (TrainingTargetCreate.name).
func TestFormatValidationErrorNameContentFilterHint(t *testing.T) {
	in := &gen.ValidationError{
		nameContentFilterField: {"Un problème inattendu est survenu. Réessayez."},
	}
	got := formatValidationError(in)
	if !strings.Contains(got, nameContentFilterField) {
		t.Fatalf("expected message to name the field, got %q", got)
	}
	if !strings.Contains(got, "content filter") || !strings.Contains(got, "prefix") {
		t.Fatalf("expected reword/prefix hint, got %q", got)
	}
}

func TestNightlyRecoveryRequestAndDecode(t *testing.T) {
	var gotPath, gotHeader string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotHeader = r.Header.Get("X-Requested-With")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
			{"date":"2026-11-16","rri":1156,"rri28dayAverage":1109.5,"rmssd":56,"rmssd28dayAverage":55.9,"respirationInterval":4339,"respirationInterval28dayAverage":4388.5,"recoveryIndicator":5,"ansStatus":3.96572,"ansRate":4},
			{"date":"2026-11-17","rri":null,"rri28dayAverage":null,"rmssd":null,"rmssd28dayAverage":null,"respirationInterval":null,"respirationInterval28dayAverage":null,"recoveryIndicator":null,"ansStatus":null,"ansRate":null}
		]`))
	}))
	defer srv.Close()

	c, err := NewForTesting(srv.URL)
	if err != nil {
		t.Fatalf("NewForTesting: %v", err)
	}
	from := time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	days, err := c.NightlyRecovery(context.Background(), from, to)
	if err != nil {
		t.Fatalf("NightlyRecovery: %v", err)
	}
	if gotPath != "/api/nightly-recovery/2026-11-15/2026-12-16" {
		t.Fatalf("path = %q, want the from-1 widened request", gotPath)
	}
	if gotHeader != "XMLHttpRequest" {
		t.Fatalf("X-Requested-With = %q, want XMLHttpRequest", gotHeader)
	}
	if len(days) != 2 {
		t.Fatalf("len(days) = %d, want 2", len(days))
	}
	if got := days[0].Rri.Value; got != 1156 {
		t.Fatalf("days[0].Rri = %v, want 1156", got)
	}
	if got := days[0].AnsStatus.Value; got != 3.96572 {
		t.Fatalf("days[0].AnsStatus = %v, want 3.96572", got)
	}
	if !days[1].Rri.Set || !days[1].Rri.Null {
		t.Fatalf("days[1].Rri = %+v, want set null", days[1].Rri)
	}
}

// Flow treats the wire `from` as exclusive for recent dates (probed live
// 2026-12-16), so NightlyRecovery requests from-1 and must hand back only the
// records whose date lies in [from, to].
func TestNightlyRecoveryFiltersDaysOutsideRange(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
			{"date":"2026-11-15"},
			{"date":"2026-11-16"},
			{"date":"2026-11-17"},
			{"date":"2026-12-17"}
		]`))
	}))
	defer srv.Close()

	c, err := NewForTesting(srv.URL)
	if err != nil {
		t.Fatalf("NewForTesting: %v", err)
	}
	from := time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 11, 18, 0, 0, 0, 0, time.UTC)
	days, err := c.NightlyRecovery(context.Background(), from, to)
	if err != nil {
		t.Fatalf("NightlyRecovery: %v", err)
	}
	if gotPath != "/api/nightly-recovery/2026-11-15/2026-11-18" {
		t.Fatalf("path = %q, want the from-1 widened request", gotPath)
	}
	if len(days) != 2 {
		t.Fatalf("len(days) = %d, want 2 (2026-11-15 before from and 2026-12-17 after to must be filtered)", len(days))
	}
	if got := days[0].Date.Format(time.DateOnly); got != "2026-11-16" {
		t.Fatalf("days[0].Date = %s, want 2026-11-16", got)
	}
	if got := days[1].Date.Format(time.DateOnly); got != "2026-11-17" {
		t.Fatalf("days[1].Date = %s, want 2026-11-17", got)
	}
}

// A single-day call (from == to) must return that day: Flow answers [] for the
// exact range, so the widened from-1 request must surface the matching record.
func TestNightlyRecoverySingleDayReturnsThatDay(t *testing.T) {
	var gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		// Mirrors the live from-1 response: both the widened day and the
		// requested one come back; only the latter is in range.
		_, _ = w.Write([]byte(`[{"date":"2026-12-15"},{"date":"2026-12-16"}]`))
	}))
	defer srv.Close()

	c, err := NewForTesting(srv.URL)
	if err != nil {
		t.Fatalf("NewForTesting: %v", err)
	}
	day := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	days, err := c.NightlyRecovery(context.Background(), day, day)
	if err != nil {
		t.Fatalf("NightlyRecovery: %v", err)
	}
	if gotPath != "/api/nightly-recovery/2026-12-15/2026-12-16" {
		t.Fatalf("path = %q, want the from-1 widened request", gotPath)
	}
	if len(days) != 1 {
		t.Fatalf("len(days) = %d, want 1", len(days))
	}
	if got := days[0].Date.Format(time.DateOnly); got != "2026-12-16" {
		t.Fatalf("days[0].Date = %s, want 2026-12-16", got)
	}
}

func TestNightlyRecoveryErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
	}))
	defer srv.Close()
	c, err := NewForTesting(srv.URL)
	if err != nil {
		t.Fatalf("NewForTesting: %v", err)
	}
	from := time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	if _, err := c.NightlyRecovery(context.Background(), from, to); err == nil {
		t.Fatal("NightlyRecovery on 400: want error, got nil")
	} else if !strings.Contains(err.Error(), "range") {
		t.Fatalf("NightlyRecovery on 400: err = %v, want range rejection", err)
	}

	unauthSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer unauthSrv.Close()
	uc, err := NewForTesting(unauthSrv.URL)
	if err != nil {
		t.Fatalf("NewForTesting: %v", err)
	}
	if _, err := uc.NightlyRecovery(context.Background(), from, to); !errors.Is(err, ErrLoginFailed) {
		t.Fatalf("NightlyRecovery on 401: err = %v, want ErrLoginFailed", err)
	}
}

func TestNightlyRecoveryRejectsReversedRangeWithoutRequest(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer srv.Close()
	c, err := NewForTesting(srv.URL)
	if err != nil {
		t.Fatalf("NewForTesting: %v", err)
	}
	from := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC)
	if _, err := c.NightlyRecovery(context.Background(), from, to); err == nil {
		t.Fatal("NightlyRecovery reversed range: want error, got nil")
	}
	if called {
		t.Fatal("NightlyRecovery reversed range sent an HTTP request")
	}
	to = from.AddDate(0, 0, NightlyRecoveryRangeMaxDays+1)
	if _, err := c.NightlyRecovery(context.Background(), from, to); err == nil {
		t.Fatal("NightlyRecovery over-long range: want error, got nil")
	}
	if called {
		t.Fatal("NightlyRecovery over-long range sent an HTTP request")
	}
}

func TestNightlyRecoveryAccepts365InclusiveDays(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	}))
	defer srv.Close()
	c, err := NewForTesting(srv.URL)
	if err != nil {
		t.Fatalf("NewForTesting: %v", err)
	}
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	to := from.AddDate(0, 0, NightlyRecoveryRangeMaxDays-1)
	if _, err := c.NightlyRecovery(context.Background(), from, to); err != nil {
		t.Fatalf("NightlyRecovery on 365 inclusive days: %v", err)
	}
	if !called {
		t.Fatal("NightlyRecovery on 365 inclusive days sent no HTTP request")
	}
}
