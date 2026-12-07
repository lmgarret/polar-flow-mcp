package exportstore

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"
)

const testTTL = time.Hour

// newTestStore returns a store whose clock reads *clock, so tests can move
// time forward by assigning to it.
func newTestStore(clock *time.Time) *Store {
	return New(testTTL, func() time.Time { return *clock })
}

func mustPut(t *testing.T, s *Store, name string, data []byte) Entry {
	t.Helper()
	e, err := s.Put(name, "application/gpx+xml", data)
	if err != nil {
		t.Fatalf("Put(%q): %v", name, err)
	}
	return e
}

func TestPutGet(t *testing.T) {
	clock := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	s := newTestStore(&clock)
	data := []byte("<gpx/>")

	e := mustPut(t, s, "session-1.gpx", data)
	if len(e.ID) != 43 {
		t.Errorf("ID length = %d, want 43", len(e.ID))
	}
	sum := sha256.Sum256(data)
	if e.SHA256 != hex.EncodeToString(sum[:]) {
		t.Errorf("SHA256 = %q, want %x", e.SHA256, sum)
	}
	if !e.Created.Equal(clock) || !e.Expires.Equal(clock.Add(testTTL)) {
		t.Errorf("Created/Expires = %v/%v, want %v/%v", e.Created, e.Expires, clock, clock.Add(testTTL))
	}
	if e.Name != "session-1.gpx" || e.MIME != "application/gpx+xml" {
		t.Errorf("Name/MIME = %q/%q", e.Name, e.MIME)
	}

	got, ok := s.Get(e.ID)
	if !ok {
		t.Fatal("Get: entry not found")
	}
	if !reflect.DeepEqual(got, e) {
		t.Errorf("Get = %+v, want %+v", got, e)
	}

	e2 := mustPut(t, s, "session-1.gpx", data)
	if e2.ID == e.ID {
		t.Error("two Puts of the same bytes share an ID")
	}
}

func TestPutCopiesData(t *testing.T) {
	clock := time.Unix(0, 0)
	s := newTestStore(&clock)
	data := []byte("abc")
	e := mustPut(t, s, "a.gpx", data)
	data[0] = 'X'
	got, _ := s.Get(e.ID)
	if string(got.Data) != "abc" {
		t.Errorf("stored data = %q, want %q (Put must copy)", got.Data, "abc")
	}
}

func TestPutRejectsBadName(t *testing.T) {
	clock := time.Unix(0, 0)
	s := newTestStore(&clock)
	for _, name := range []string{"", "a/b.gpx", `a"b.gpx`, `a\b.gpx`, "a\nb.gpx"} {
		if _, err := s.Put(name, "application/gpx+xml", []byte("x")); err == nil {
			t.Errorf("Put(%q): want error", name)
		}
	}
	if s.Len() != 0 {
		t.Errorf("Len = %d after rejected Puts, want 0", s.Len())
	}
}

func TestExpiry(t *testing.T) {
	start := time.Unix(1000, 0)
	clock := start
	s := newTestStore(&clock)
	e := mustPut(t, s, "a.gpx", []byte("x"))

	clock = start.Add(testTTL - time.Nanosecond)
	if _, ok := s.Get(e.ID); !ok {
		t.Error("Get one nanosecond before expiry: not found")
	}
	clock = start.Add(testTTL + time.Nanosecond)
	if _, ok := s.Get(e.ID); ok {
		t.Error("Get after expiry: found")
	}
	if s.Len() != 0 {
		t.Errorf("Len after expiry = %d, want 0", s.Len())
	}
}

func TestSweep(t *testing.T) {
	start := time.Unix(1000, 0)
	clock := start
	s := newTestStore(&clock)
	mustPut(t, s, "a.gpx", []byte("x"))
	clock = start.Add(testTTL / 2)
	late := mustPut(t, s, "b.gpx", []byte("y"))
	clock = start.Add(testTTL + time.Second)
	s.Sweep()
	if s.Len() != 1 {
		t.Fatalf("Len after Sweep = %d, want 1", s.Len())
	}
	if _, ok := s.Get(late.ID); !ok {
		t.Error("unexpired entry dropped by Sweep")
	}
}

func TestMultiRead(t *testing.T) {
	clock := time.Unix(0, 0)
	s := newTestStore(&clock)
	e := mustPut(t, s, "a.gpx", []byte("x"))
	for i := range 3 {
		if _, ok := s.Get(e.ID); !ok {
			t.Fatalf("Get #%d: not found", i+1)
		}
	}
}

func TestEvictsOldestByCount(t *testing.T) {
	clock := time.Unix(0, 0)
	s := newTestStore(&clock)
	ids := make([]string, 0, MaxEntries+1)
	for i := range MaxEntries + 1 {
		ids = append(ids, mustPut(t, s, fmt.Sprintf("s-%d.gpx", i), []byte{byte(i)}).ID)
	}
	if _, ok := s.Get(ids[0]); ok {
		t.Error("oldest entry not evicted")
	}
	for i, id := range ids[1:] {
		if _, ok := s.Get(id); !ok {
			t.Errorf("entry %d evicted, want present", i+1)
		}
	}
	if s.Len() != MaxEntries {
		t.Errorf("Len = %d, want %d", s.Len(), MaxEntries)
	}
}

func TestEvictsOldestByBytes(t *testing.T) {
	clock := time.Unix(0, 0)
	s := newTestStore(&clock)
	const size = 12 << 20
	var ids []string
	for i := range 3 {
		ids = append(ids, mustPut(t, s, fmt.Sprintf("s-%d.gpx", i), make([]byte, size)).ID)
	}
	if _, ok := s.Get(ids[0]); ok {
		t.Error("oldest entry not evicted")
	}
	total := 0
	for _, id := range ids[1:] {
		e, ok := s.Get(id)
		if !ok {
			t.Fatal("newer entry evicted")
		}
		total += len(e.Data)
	}
	if total > MaxBytes {
		t.Errorf("total bytes = %d, want ≤ %d", total, MaxBytes)
	}
}

func TestPutTooLarge(t *testing.T) {
	clock := time.Unix(0, 0)
	s := newTestStore(&clock)
	e := mustPut(t, s, "a.gpx", []byte("x"))
	if _, err := s.Put("big.gpx", "application/gpx+xml", make([]byte, MaxBytes+1)); err == nil {
		t.Fatal("Put of MaxBytes+1: want error")
	}
	if s.Len() != 1 {
		t.Errorf("Len = %d, want 1", s.Len())
	}
	if _, ok := s.Get(e.ID); !ok {
		t.Error("existing entry evicted by rejected Put")
	}
}

func TestConcurrentPutGet(t *testing.T) {
	var mu sync.Mutex
	clock := time.Unix(0, 0)
	s := New(testTTL, func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return clock
	})
	var wg sync.WaitGroup
	errs := make(chan error, 50)
	for i := range 50 {
		wg.Go(func() {
			data := []byte(fmt.Sprintf("payload-%d", i))
			e, err := s.Put(fmt.Sprintf("s-%d.gpx", i), "application/gpx+xml", data)
			if err != nil {
				errs <- err
				return
			}
			got, ok := s.Get(e.ID)
			if ok && !bytes.Equal(got.Data, data) {
				errs <- fmt.Errorf("goroutine %d got another entry's data %q", i, got.Data)
			}
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	if n := s.Len(); n > MaxEntries {
		t.Errorf("Len = %d, want ≤ %d", n, MaxEntries)
	}
}

// --- handler ---

func newMux(s *Store) *http.ServeMux {
	mux := http.NewServeMux()
	mux.Handle("GET /exports/{id}/{filename}", s.Handler())
	return mux
}

func serve(t *testing.T, mux http.Handler, method, path string, header http.Header) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), method, path, nil)
	for k, v := range header {
		req.Header[k] = v
	}
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec
}

var gpxBody = []byte(`<?xml version="1.0"?><gpx version="1.1" creator="test"></gpx>`)

func TestHandlerServes(t *testing.T) {
	clock := time.Unix(1000, 0)
	s := newTestStore(&clock)
	e := mustPut(t, s, "session-1.gpx", gpxBody)

	rec := serve(t, newMux(s), http.MethodGet, "/exports/"+e.ID+"/session-1.gpx", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !bytes.Equal(rec.Body.Bytes(), gpxBody) {
		t.Errorf("body = %q, want %q", rec.Body.Bytes(), gpxBody)
	}
	want := map[string]string{
		"Content-Type":           "application/gpx+xml",
		"Content-Disposition":    `attachment; filename="session-1.gpx"`,
		"Cache-Control":          "no-store",
		"X-Content-Type-Options": "nosniff",
	}
	for k, v := range want {
		if got := rec.Header().Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
}

func TestHandlerHead(t *testing.T) {
	clock := time.Unix(1000, 0)
	s := newTestStore(&clock)
	e := mustPut(t, s, "session-1.gpx", gpxBody)

	rec := serve(t, newMux(s), http.MethodHead, "/exports/"+e.ID+"/session-1.gpx", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if rec.Body.Len() != 0 {
		t.Errorf("HEAD body length = %d, want 0", rec.Body.Len())
	}
	if got, want := rec.Header().Get("Content-Length"), fmt.Sprint(len(gpxBody)); got != want {
		t.Errorf("Content-Length = %q, want %q", got, want)
	}
}

func TestHandlerRange(t *testing.T) {
	clock := time.Unix(1000, 0)
	s := newTestStore(&clock)
	e := mustPut(t, s, "session-1.gpx", gpxBody)

	rec := serve(t, newMux(s), http.MethodGet, "/exports/"+e.ID+"/session-1.gpx",
		http.Header{"Range": {"bytes=0-9"}})
	if rec.Code != http.StatusPartialContent {
		t.Fatalf("status = %d, want 206", rec.Code)
	}
	if !bytes.Equal(rec.Body.Bytes(), gpxBody[:10]) {
		t.Errorf("body = %q, want %q", rec.Body.Bytes(), gpxBody[:10])
	}
}

func TestHandlerNotFoundIsUniform(t *testing.T) {
	start := time.Unix(1000, 0)
	clock := start
	s := newTestStore(&clock)
	mux := newMux(s)

	old := mustPut(t, s, "session-1.gpx", gpxBody)
	clock = start.Add(testTTL / 2)
	live := mustPut(t, s, "session-2.gpx", gpxBody)
	clock = start.Add(testTTL + time.Second) // old expired, live still valid

	unknown := serve(t, mux, http.MethodGet, "/exports/AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA/session-1.gpx", nil)
	expired := serve(t, mux, http.MethodGet, "/exports/"+old.ID+"/session-1.gpx", nil)
	wrongName := serve(t, mux, http.MethodGet, "/exports/"+live.ID+"/session-1.gpx", nil)

	if unknown.Code != http.StatusNotFound {
		t.Fatalf("unknown status = %d, want 404", unknown.Code)
	}
	for name, rec := range map[string]*httptest.ResponseRecorder{"expired": expired, "wrong filename": wrongName} {
		if rec.Code != unknown.Code {
			t.Errorf("%s status = %d, want %d", name, rec.Code, unknown.Code)
		}
		if !bytes.Equal(rec.Body.Bytes(), unknown.Body.Bytes()) {
			t.Errorf("%s body = %q, want %q", name, rec.Body.Bytes(), unknown.Body.Bytes())
		}
		if !reflect.DeepEqual(rec.Header(), unknown.Header()) {
			t.Errorf("%s headers = %v, want %v", name, rec.Header(), unknown.Header())
		}
	}
	if bytes.Contains(expired.Body.Bytes(), []byte(old.ID)) || bytes.Contains(wrongName.Body.Bytes(), []byte(live.ID)) {
		t.Error("404 body echoes the id")
	}
}
