package main

import (
	"bytes"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mark3labs/mcp-go/server"

	"github.com/lmgarret/polar-flow-mcp/internal/config"
	"github.com/lmgarret/polar-flow-mcp/internal/exportstore"
	"github.com/lmgarret/polar-flow-mcp/internal/flow"
)

// A route file above mcp-go's 4 MiB default body limit must still reach the
// handler: import_route accepts up to 25 MB inline.
func TestStreamableHTTPBodyLimit(t *testing.T) {
	h := newStreamableHTTPServer(server.NewMCPServer("test", "0"))

	post := func(size int) int {
		body := `{"jsonrpc":"2.0","id":1,"method":"ping","params":{"_pad":"` + strings.Repeat("a", size) + `"}}`
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/mcp", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}

	if code := post(8 << 20); code == http.StatusRequestEntityTooLarge {
		t.Fatalf("8 MiB body rejected with %d; want it under the limit", code)
	}
	if code := post(maxRequestBodyBytes + 1); code != http.StatusRequestEntityTooLarge {
		t.Fatalf("body over maxRequestBodyBytes: got %d, want 413", code)
	}
}

const validPolicy = `{"zones": [{"name": "w", "polygon": [[0,0],[0,1],[1,1]]}]}`

// bufferLogger returns a logger writing text records to buf.
func bufferLogger(buf *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
}

func writePolicy(t *testing.T, content string, mode os.FileMode) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "privacy.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadPrivacyPolicy(t *testing.T) {
	t.Run("private file loads without warning", func(t *testing.T) {
		var buf bytes.Buffer
		p, err := loadPrivacyPolicy(writePolicy(t, validPolicy, 0o600), bufferLogger(&buf))
		if err != nil || p == nil {
			t.Fatalf("policy = %v, err = %v", p, err)
		}
		if buf.Len() != 0 {
			t.Errorf("unexpected log output: %s", buf.String())
		}
	})

	t.Run("world-readable file loads with one warning", func(t *testing.T) {
		var buf bytes.Buffer
		p, err := loadPrivacyPolicy(writePolicy(t, validPolicy, 0o644), bufferLogger(&buf))
		if err != nil || p == nil {
			t.Fatalf("policy = %v, err = %v", p, err)
		}
		out := buf.String()
		if strings.Count(out, "\n") != 1 || !strings.Contains(out, "level=WARN") {
			t.Errorf("want exactly one warning record, got: %s", out)
		}
	})

	t.Run("invalid JSON names the path", func(t *testing.T) {
		path := writePolicy(t, `{not json`, 0o600)
		_, err := loadPrivacyPolicy(path, bufferLogger(&bytes.Buffer{}))
		if err == nil || !strings.Contains(err.Error(), path) {
			t.Fatalf("error = %v, want one containing %s", err, path)
		}
	})

	t.Run("missing file", func(t *testing.T) {
		_, err := loadPrivacyPolicy(filepath.Join(t.TempDir(), "absent.json"), bufferLogger(&bytes.Buffer{}))
		if err == nil {
			t.Fatal("want an error for a missing file")
		}
	})
}

func TestRedactPath(t *testing.T) {
	cases := map[string]string{
		"/exports/abc/session-1.gpx":   "/exports/…",
		"/exports/":                    "/exports/…",
		"/mcp":                         "/mcp",
		"/exportsx":                    "/exportsx",
		"/exports":                     "/exports",
		"//exports/abc/session-1.gpx":  "/exports/…",
		"/./exports/abc/session-1.gpx": "/exports/…",
		"/mcp/../exports/abc/f.gpx":    "/exports/…",
	}
	for in, want := range cases {
		if got := redactPath(in); got != want {
			t.Errorf("redactPath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestHTTPLoggingRedactsExportPath(t *testing.T) {
	for _, target := range []string{"/exports/SECRETID/f.gpx", "//exports/SECRETID/f.gpx"} {
		var buf bytes.Buffer
		h := withHTTPLogging(http.NotFoundHandler(), bufferLogger(&buf))
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://polar.test"+target, nil)
		h.ServeHTTP(httptest.NewRecorder(), req)
		out := buf.String()
		if out == "" {
			t.Fatalf("%s: no access-log record written", target)
		}
		if strings.Contains(out, "SECRETID") {
			t.Errorf("%s: export id leaked into the log: %s", target, out)
		}
	}
}

// The export route is mounted on the bare mux: it answers without the
// credentials the /mcp guard demands.
func TestExportRouteOutsideAuth(t *testing.T) {
	store := exportstore.New(10*time.Minute, time.Now)
	e, err := store.Put("session-1.gpx", "application/gpx+xml", []byte("<gpx/>"))
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	guarded := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnauthorized) })
	mux.Handle("/mcp", guarded)
	registerExportRoute(mux, store)

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/exports/"+e.ID+"/session-1.gpx", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "<gpx/>" {
		t.Errorf("GET export: status %d body %q", rec.Code, rec.Body.String())
	}

	// nil store (feature disabled): no route.
	off := http.NewServeMux()
	registerExportRoute(off, nil)
	rec = httptest.NewRecorder()
	off.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("disabled export route: status %d, want 404", rec.Code)
	}
}

func TestSweepExportDir(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	files := map[string]time.Duration{
		"session-old.gpx":   -11 * time.Minute,
		"session-fresh.gpx": -1 * time.Minute,
		"other-old.gpx":     -11 * time.Minute,
	}
	for name, age := range files {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, now.Add(age), now.Add(age)); err != nil {
			t.Fatal(err)
		}
	}
	sweepExportDir(dir, 10*time.Minute, now, bufferLogger(&bytes.Buffer{}))
	for name, wantExists := range map[string]bool{
		"session-old.gpx": false, "session-fresh.gpx": true, "other-old.gpx": true,
	} {
		_, err := os.Stat(filepath.Join(dir, name))
		if exists := err == nil; exists != wantExists {
			t.Errorf("%s exists = %v, want %v", name, exists, wantExists)
		}
	}
}

func TestSetupExports(t *testing.T) {
	cfg := &config.Config{
		Transport:         "stdio",
		PrivacyPolicyPath: writePolicy(t, validPolicy, 0o600),
		ExportBaseURL:     "https://polar.example.com",
		ExportDir:         t.TempDir(),
		ExportTTL:         10 * time.Minute,
	}
	exp, err := setupExports(t.Context(), cfg, bufferLogger(&bytes.Buffer{}))
	if err != nil || exp == nil || exp.policy == nil || exp.store == nil {
		t.Fatalf("setupExports = %+v, %v", exp, err)
	}
	if exp.baseURL != "" || exp.dir != cfg.ExportDir {
		t.Errorf("stdio: baseURL = %q (want empty), dir = %q", exp.baseURL, exp.dir)
	}

	cfg.Transport = "http"
	exp, err = setupExports(t.Context(), cfg, bufferLogger(&bytes.Buffer{}))
	if err != nil || exp.baseURL != cfg.ExportBaseURL {
		t.Fatalf("http: baseURL = %q, err = %v", exp.baseURL, err)
	}

	cfg.PrivacyPolicyPath = writePolicy(t, `{`, 0o600)
	if _, err := setupExports(t.Context(), cfg, bufferLogger(&bytes.Buffer{})); err == nil {
		t.Error("want an error for an invalid policy")
	}
}

func TestSetupExportsDisabled(t *testing.T) {
	exp, err := setupExports(t.Context(), &config.Config{}, bufferLogger(&bytes.Buffer{}))
	if err != nil || exp != nil {
		t.Fatalf("setupExports with no policy = %v, %v; want nil, nil", exp, err)
	}
}

// export_training_session_gpx exists only when a privacy policy was loaded.
func TestRegisterExportTool(t *testing.T) {
	fc, err := flow.NewForTesting("http://127.0.0.1:1")
	if err != nil {
		t.Fatal(err)
	}
	const name = "export_training_session_gpx"

	off := server.NewMCPServer("test", "0")
	registerExportTool(off, fc, nil)
	if _, ok := off.ListTools()[name]; ok {
		t.Errorf("%s is registered without a privacy policy", name)
	}

	cfg := &config.Config{
		Transport:         "http",
		PrivacyPolicyPath: writePolicy(t, validPolicy, 0o600),
		ExportBaseURL:     "https://polar.example.com",
		ExportTTL:         10 * time.Minute,
	}
	exp, err := setupExports(t.Context(), cfg, bufferLogger(&bytes.Buffer{}))
	if err != nil || exp == nil {
		t.Fatalf("setupExports = %v, %v", exp, err)
	}
	on := server.NewMCPServer("test", "0")
	registerExportTool(on, fc, exp)
	if _, ok := on.ListTools()[name]; !ok {
		t.Errorf("%s is not registered with a privacy policy", name)
	}
}
