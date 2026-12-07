// polar-flow-mcp is the MCP server that exposes Polar Flow web API tools.
//
// Single-user mode: the server logs into one Polar Flow account
// (POLAR_EMAIL / POLAR_PASSWORD) and acts as that user for every MCP request.
// To serve multiple accounts, run multiple instances.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/joho/godotenv"
	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/lmgarret/polar-flow-mcp/internal/auth"
	"github.com/lmgarret/polar-flow-mcp/internal/config"
	"github.com/lmgarret/polar-flow-mcp/internal/convert"
	"github.com/lmgarret/polar-flow-mcp/internal/exportstore"
	"github.com/lmgarret/polar-flow-mcp/internal/flow"
	"github.com/lmgarret/polar-flow-mcp/internal/mcp"
	"github.com/lmgarret/polar-flow-mcp/internal/trackprivacy"
)

// Build metadata, injected at link time via -ldflags "-X main.version=…".
// Defaults mirror the Dockerfile ARG defaults for `go build`/`go run` locally.
var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

// catalogueCacheTTL is how long a client may reuse this server's tool, prompt,
// and resource catalogues before revalidating. They only change when the binary
// does, so this trades nothing for a round-trip saved per call; it is kept short
// enough that a client holding a stale catalogue across a redeploy recovers in
// minutes rather than for the life of its connection.
const catalogueCacheTTL = 5 * time.Minute

func main() {
	initLogging()
	slog.Info("polar-flow-mcp", "version", version, "commit", commit, "date", date)

	cfg, err := config.Load()
	if err != nil {
		slog.Error("startup failed", "error", err)
		os.Exit(1)
	}
	config.LogStartupBanner(cfg)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	flowClient, err := flow.New(ctx, flow.Config{
		Email:    cfg.PolarEmail,
		Password: cfg.PolarPassword,
		JarPath:  cfg.CookieJarPath,
		Logger:   slog.Default(),
	})
	if err != nil {
		if errors.Is(err, flow.ErrLoginFailed) {
			slog.Error("Polar credentials rejected — check POLAR_EMAIL / POLAR_PASSWORD", "error", err)
		} else {
			slog.Error("failed to initialise Polar Flow client", "error", err)
		}
		os.Exit(1)
	}
	defer func() { _ = flowClient.Close() }()

	mcpServer := server.NewMCPServer(
		"polar-flow-mcp",
		version,
		server.WithToolCapabilities(true),
		server.WithResourceCapabilities(false, false),
		// The write tools ask the user to confirm before they touch the diary
		// (see internal/mcp/confirm.go).
		server.WithElicitation(),
		// Every catalogue this server serves is fixed at build time: the tools
		// are registered once at startup with no tool filter and no per-session
		// set, and the MCP-app UI resources are go:embed'ed into the binary. So
		// the list and read results are identical for every caller and change
		// only when the binary does — public scope, not private. The hint is
		// only emitted to clients on protocol 2026-07-28 or later; everyone
		// else revalidates exactly as before.
		server.WithCacheHints(catalogueCacheTTL.Milliseconds(), mcpgo.CacheScopePublic),
	)
	mcp.RegisterTools(mcpServer, flowClient)
	mcp.RegisterResources(mcpServer)

	exp, err := setupExports(ctx, cfg, slog.Default())
	if err != nil {
		slog.Error("failed to initialise GPX export", "error", err)
		os.Exit(1)
	}
	var exportStore *exportstore.Store
	if exp != nil {
		exportStore = exp.store
	}
	registerExportTool(mcpServer, flowClient, exp)

	// Warm up the Polar session in the background. Login is deferred out of the
	// startup path (so the transport serves the MCP handshake immediately); this
	// gets it ready before the first tool call and surfaces credential problems
	// early, without blocking the listener.
	go func() {
		if err := flowClient.EnsureSession(ctx); err != nil {
			switch {
			case errors.Is(err, context.Canceled):
				// Shutting down before warm-up finished — nothing to report.
			case errors.Is(err, flow.ErrLoginFailed):
				slog.Error("flow: warm-up login failed — credentials rejected? check POLAR_EMAIL / POLAR_PASSWORD", "error", err)
			default:
				slog.Warn("flow: warm-up login failed — will retry on first request", "error", err)
			}
		}
	}()

	switch cfg.Transport {
	case "stdio":
		runStdio(ctx, mcpServer)
	case "http":
		runHTTP(ctx, cfg, mcpServer, exportStore)
	default:
		slog.Error("unsupported transport", "transport", cfg.Transport)
		os.Exit(1)
	}
}

func runStdio(ctx context.Context, mcpServer *server.MCPServer) {
	slog.Info("stdio transport active")
	stdioSrv := server.NewStdioServer(mcpServer)
	if err := stdioSrv.Listen(ctx, os.Stdin, os.Stdout); err != nil && !errors.Is(err, context.Canceled) {
		slog.Error("stdio server error", "error", err)
		os.Exit(1)
	}
}

// maxRequestBodyBytes bounds a POST to /mcp. mcp-go's default (4 MiB) is below
// the 25 MB route file import_route accepts inline; doubling it leaves room for
// JSON string escaping of the GPX/TCX content.
const maxRequestBodyBytes = 2 * convert.MaxRouteFileBytes

func newStreamableHTTPServer(mcpServer *server.MCPServer) *server.StreamableHTTPServer {
	return server.NewStreamableHTTPServer(mcpServer, server.WithMaxRequestBodyBytes(maxRequestBodyBytes))
}

// runHTTP serves /mcp (behind the configured inbound auth) and, when
// exportStore is non-nil, the export download route (outside it).
func runHTTP(ctx context.Context, cfg *config.Config, mcpServer *server.MCPServer, exportStore *exportstore.Store) {
	if !cfg.OAuth.Enabled && cfg.APIKey == "" && cfg.BindAddress != "127.0.0.1" && cfg.BindAddress != "::1" {
		slog.Warn(
			"BIND_ADDRESS is not localhost and inbound auth is disabled — /mcp is unauthenticated; "+
				"set MCP_API_KEY for static-key auth, OAUTH_PUBLIC_URL for OAuth, or front the "+
				"server with a trusted proxy",
			"bind_address", cfg.BindAddress,
		)
	}

	httpMCPServer := newStreamableHTTPServer(mcpServer)

	// Wrap the MCP handler with inbound auth when configured. The two mechanisms
	// are mutually exclusive (config.Load enforces it): OAuth also mounts the
	// authorization-server endpoints, the static API key needs no extra routes.
	// With neither, this is the bare handler (historical behaviour).
	var mcpHandler http.Handler = httpMCPServer
	mux := http.NewServeMux()
	switch {
	case cfg.APIKey != "":
		mcpHandler = auth.NewAPIKeyGuard(cfg.APIKey, slog.Default()).Middleware(httpMCPServer)
	case cfg.OAuth.Enabled:
		authn, err := auth.New(auth.Config{
			Issuer:            cfg.OAuth.PublicURL,
			Resource:          cfg.OAuth.Resource,
			AllowedEmails:     cfg.OAuth.AllowedEmails,
			AllowedGroups:     cfg.OAuth.AllowedGroups,
			AllowedOrigins:    cfg.OAuth.AllowedOrigins,
			EmailHeader:       cfg.OAuth.EmailHeader,
			GroupsHeader:      cfg.OAuth.GroupsHeader,
			TrustedProxies:    cfg.OAuth.TrustedProxies,
			ExtraRedirectURIs: cfg.OAuth.ExtraRedirectURIs,
			SigningKeyPath:    cfg.OAuth.SigningKeyPath,
			AccessTTL:         cfg.OAuth.AccessTTL,
			RefreshTTL:        cfg.OAuth.RefreshTTL,
			Logger:            slog.Default(),
		})
		if err != nil {
			slog.Error("failed to initialise OAuth", "error", err)
			os.Exit(1)
		}
		mcpHandler = authn.ProtectedHandler(httpMCPServer)
		authn.RegisterRoutes(mux)
	}

	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, "ok")
	})
	mux.Handle("/mcp", mcpHandler)
	mux.Handle("/mcp/", mcpHandler)
	registerExportRoute(mux, exportStore)

	srv := &http.Server{
		Addr:    cfg.BindAddress + ":" + cfg.Port,
		Handler: withHTTPLogging(mux, slog.Default()),
		// No WriteTimeout: the streamable-HTTP transport holds GET requests open
		// as long-lived SSE streams for server→client notifications, and a
		// WriteTimeout would force-close them on a fixed interval. ReadHeaderTimeout
		// still guards against slow-header (slowloris) clients.
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	slog.Info("server listening", "addr", srv.Addr)

	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			slog.Error("server error", "error", err)
			os.Exit(1)
		}
	}()
	<-ctx.Done()
	slog.Info("shutting down")
	shutCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutCtx)
}

// withHTTPLogging logs one line per HTTP request reaching the server: the HTTP
// method, path, the JSON-RPC method carried in the body (e.g. "initialize",
// "tools/call"), the response status, and the duration. This is the access log
// that makes transport-level problems — a handshake that never gets answered, a
// request that arrives before the listener is ready — visible at a glance.
// Health-probe traffic on /healthz is logged at debug to avoid drowning it out.
// Export download paths are redacted (see redactPath): their id is the only
// credential guarding the file.
func withHTTPLogging(next http.Handler, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rpc := rpcMethod(r)
		sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(sw, r)

		level := slog.LevelInfo
		if r.URL.Path == "/healthz" {
			level = slog.LevelDebug
		}
		log.Log(r.Context(), level, "http: request",
			"method", r.Method,
			"path", redactPath(r.URL.Path),
			"rpc_method", rpc,
			"status", sw.status,
			"duration_ms", time.Since(start).Milliseconds(),
			"remote", r.RemoteAddr,
			"session", r.Header.Get("Mcp-Session-Id"),
		)
	})
}

// exportsPrefix is the path prefix of the export download route.
const exportsPrefix = "/exports/"

// redactPath returns "/exports/…" for any path under /exports/, else the path.
// The path is also checked in cleaned form, so a non-canonical spelling such as
// "//exports/<id>/…" (which the mux answers with a redirect) is redacted too.
func redactPath(p string) string {
	if strings.HasPrefix(p, exportsPrefix) || strings.HasPrefix(path.Clean(p), exportsPrefix) {
		return exportsPrefix + "…"
	}
	return p
}

// registerExportRoute mounts the export download route on mux when store is
// non-nil. It is deliberately NOT wrapped by the inbound auth middleware: the
// unguessable id in the path is the authorisation (and is never logged).
func registerExportRoute(mux *http.ServeMux, store *exportstore.Store) {
	if store == nil {
		return
	}
	mux.Handle("GET "+exportsPrefix+"{id}/{filename}", store.Handler())
}

// exports is the GPX-export wiring handed to the export tool.
type exports struct {
	policy  *trackprivacy.Policy
	store   *exportstore.Store
	baseURL string // download origin; empty on stdio (no download route there)
	dir     string // optional on-disk copy directory (EXPORT_DIR)
}

// registerExportTool registers export_training_session_gpx when exports are
// enabled (exp non-nil, i.e. a privacy policy was loaded); otherwise the tool
// does not exist.
func registerExportTool(s *server.MCPServer, fc *flow.Client, exp *exports) {
	if exp == nil {
		return
	}
	mcp.RegisterExportTool(s, fc, mcp.ExportDeps{
		Policy:  exp.policy,
		Store:   exp.store,
		BaseURL: exp.baseURL,
		Dir:     exp.dir,
	})
}

// exportJanitorInterval is how often expired exports are swept.
const exportJanitorInterval = time.Minute

// setupExports loads the privacy policy, creates the export store and starts
// the janitor that expires exports until ctx is done. It returns nil, nil when
// PRIVACY_POLICY_PATH is unset: the feature is off.
func setupExports(ctx context.Context, cfg *config.Config, log *slog.Logger) (*exports, error) {
	if cfg.PrivacyPolicyPath == "" {
		return nil, nil
	}
	policy, err := loadPrivacyPolicy(cfg.PrivacyPolicyPath, log)
	if err != nil {
		return nil, err
	}
	exp := &exports{
		policy: policy,
		store:  exportstore.New(cfg.ExportTTL, time.Now),
		dir:    cfg.ExportDir,
	}
	if cfg.Transport == "http" {
		exp.baseURL = cfg.ExportBaseURL
	}
	go runExportJanitor(ctx, exp.store, exp.dir, cfg.ExportTTL, log)
	log.Info("GPX export enabled",
		"zones", len(policy.Zones()),
		"base_url", exp.baseURL,
		"export_dir", exp.dir,
		"ttl", cfg.ExportTTL,
	)
	return exp, nil
}

// loadPrivacyPolicy opens and validates the policy file; warns when the file
// is readable by group or other.
func loadPrivacyPolicy(path string, log *slog.Logger) (*trackprivacy.Policy, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open privacy policy: %w", err)
	}
	defer func() { _ = f.Close() }()

	if fi, err := f.Stat(); err == nil && fi.Mode().Perm()&0o044 != 0 {
		log.Warn("privacy policy file is readable by group or other — it locates your privacy zones; chmod 600 it",
			"path", path, "mode", fi.Mode().Perm().String())
	}

	policy, err := trackprivacy.LoadPolicy(f)
	if err != nil {
		return nil, fmt.Errorf("privacy policy %s: %w", path, err)
	}
	return policy, nil
}

// runExportJanitor sweeps expired exports from store, and from dir when set,
// every exportJanitorInterval until ctx is done.
func runExportJanitor(ctx context.Context, store *exportstore.Store, dir string, ttl time.Duration, log *slog.Logger) {
	ticker := time.NewTicker(exportJanitorInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			store.Sweep()
			if dir != "" {
				sweepExportDir(dir, ttl, now, log)
			}
		}
	}
}

// sweepExportDir removes the regular files named session-*.gpx in dir whose
// modification time is older than ttl at now. Best effort: failures are logged
// and skipped.
func sweepExportDir(dir string, ttl time.Duration, now time.Time, log *slog.Logger) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		log.Warn("export janitor: cannot read EXPORT_DIR", "dir", dir, "error", err)
		return
	}
	for _, e := range entries {
		if ok, _ := filepath.Match("session-*.gpx", e.Name()); !ok || !e.Type().IsRegular() {
			continue
		}
		info, err := e.Info()
		if err != nil || now.Sub(info.ModTime()) <= ttl {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.Warn("export janitor: cannot remove expired export", "file", e.Name(), "error", err)
		}
	}
}

// rpcMethod peeks the JSON-RPC method from a POST body without consuming it: it
// buffers the body and restores it for the next handler. Returns "" for non-POST
// requests or bodies that aren't a JSON-RPC message.
func rpcMethod(r *http.Request) string {
	if r.Method != http.MethodPost || r.Body == nil {
		return ""
	}
	body, err := io.ReadAll(r.Body)
	_ = r.Body.Close()
	if err != nil {
		return ""
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	var msg struct {
		Method string `json:"method"`
	}
	_ = json.Unmarshal(body, &msg)
	return msg.Method
}

// statusWriter wraps http.ResponseWriter to capture the response status code,
// while preserving the http.Flusher the streamable-HTTP SSE transport relies on.
type statusWriter struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (w *statusWriter) WriteHeader(code int) {
	if !w.wrote {
		w.status = code
		w.wrote = true
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	w.wrote = true
	return w.ResponseWriter.Write(b)
}

// Flush forwards to the underlying writer so SSE streaming keeps working.
func (w *statusWriter) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// initLogging loads .env then configures slog. Must run before config.Load().
func initLogging() {
	if err := godotenv.Load(); err != nil && !os.IsNotExist(err) {
		slog.Error("failed to parse .env", "error", err)
		os.Exit(1)
	}
	if err := setupLogging(); err != nil {
		slog.Error("failed to set up logging", "error", err)
		os.Exit(1)
	}
	if logFile := os.Getenv("LOG_FILE"); logFile != "" {
		slog.Info("logging to file", "path", logFile)
	}
}

// setupLogging configures the default slog handler based on LOG_LEVEL and LOG_FILE.
func setupLogging() error {
	level := slog.LevelInfo
	if os.Getenv("LOG_LEVEL") == "debug" {
		level = slog.LevelDebug
	}
	out := os.Stderr
	if logFile := os.Getenv("LOG_FILE"); logFile != "" {
		f, err := os.OpenFile(logFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
		if err != nil {
			return fmt.Errorf("open log file %q: %w", logFile, err)
		}
		out = f
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(out, &slog.HandlerOptions{Level: level})))
	return nil
}
