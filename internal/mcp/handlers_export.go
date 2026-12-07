package mcp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	mcpgo "github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/lmgarret/polar-flow-mcp/internal/convert"
	"github.com/lmgarret/polar-flow-mcp/internal/exportstore"
	"github.com/lmgarret/polar-flow-mcp/internal/flow"
	"github.com/lmgarret/polar-flow-mcp/internal/trackprivacy"
)

// gpxMIMEType is the media type of an exported GPX file.
const gpxMIMEType = "application/gpx+xml"

// ExportDeps is what export_training_session_gpx needs beyond the Flow client.
type ExportDeps struct {
	Policy  *trackprivacy.Policy
	Store   *exportstore.Store
	BaseURL string // "" on stdio or when unset
	Dir     string // "" when unset
}

// sessionExport is the export_training_session_gpx payload. It never carries
// zone coordinates: the report is coordinate-free by construction.
type sessionExport struct {
	Type       string              `json:"type"` // "session_export"
	SessionID  int64               `json:"session_id"`
	ExerciseID int64               `json:"exercise_id"`
	File       exportFile          `json:"file"`
	Report     trackprivacy.Report `json:"report"`
}

type exportFile struct {
	Name        string `json:"name"`
	MIMEType    string `json:"mime_type"`
	SizeBytes   int    `json:"size_bytes"`
	SHA256      string `json:"sha256"`
	ExpiresAt   string `json:"expires_at"` // RFC 3339 UTC
	DownloadURL string `json:"download_url,omitempty"`
	Path        string `json:"path,omitempty"`
}

// exportRequest is the validated input of export_training_session_gpx.
type exportRequest struct {
	sessionID  int64
	exerciseID int64 // 0 = the first exercise
}

func parseExportRequest(req mcpgo.CallToolRequest) (exportRequest, error) {
	var in exportRequest
	var err error
	if in.sessionID, err = idArg(req, "session_id"); err != nil {
		return in, err
	}
	if v, ok, err := intArgRange(req, "exercise_id", 1, math.MaxInt64>>11, ""); err != nil {
		return in, err
	} else if ok {
		in.exerciseID = v
	}
	return in, nil
}

// exportFileName is session-<sid>.gpx, or session-<sid>-<eid>.gpx when the
// caller picked the exercise.
func exportFileName(in exportRequest) string {
	if in.exerciseID == 0 {
		return fmt.Sprintf("session-%d.gpx", in.sessionID)
	}
	return fmt.Sprintf("session-%d-%d.gpx", in.sessionID, in.exerciseID)
}

// ExportTrainingSessionGPXHandler exports one exercise of a completed session
// as a GPX file sanitised against the server's privacy policy, stores it for
// download and returns a summary. Nothing is stored or written to disk unless
// sanitising and GPX encoding both succeeded.
func ExportTrainingSessionGPXHandler(fc *flow.Client, d ExportDeps) func(context.Context, mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
	return func(ctx context.Context, req mcpgo.CallToolRequest) (*mcpgo.CallToolResult, error) {
		in, err := parseExportRequest(req)
		if err != nil {
			return mcpgo.NewToolResultError(err.Error()), nil
		}
		if d.BaseURL == "" && d.Dir == "" {
			return mcpgo.NewToolResultError("no delivery path configured: set EXPORT_BASE_URL (HTTP transport) or EXPORT_DIR"), nil
		}
		exerciseID, gpx, rep, err := sanitizedSessionGPX(ctx, fc, d.Policy, in)
		if err != nil {
			return mcpgo.NewToolResultError(err.Error()), nil
		}
		name := exportFileName(in)
		file, err := deliverExport(d, name, gpx)
		if err != nil {
			return mcpgo.NewToolResultError(err.Error()), nil
		}
		payload := sessionExport{
			Type:       "session_export",
			SessionID:  in.sessionID,
			ExerciseID: exerciseID,
			File:       file,
			Report:     rep,
		}
		result := mcpgo.NewToolResultText(exportSummary(payload))
		result.StructuredContent = payload
		return result, nil
	}
}

// toolMessage is an error whose text is a full sentence shown to the caller
// as is — here the notices get_training_session_track gives, raised as
// errors.
type toolMessage string

func (m toolMessage) Error() string { return string(m) }

// sanitizedSessionGPX fetches the session, maps the chosen exercise, applies
// the policy and encodes the result. Its errors are the tool's error texts.
func sanitizedSessionGPX(ctx context.Context, fc *flow.Client, policy *trackprivacy.Policy, in exportRequest) (int64, []byte, trackprivacy.Report, error) {
	var rep trackprivacy.Report
	details, err := fc.GetTrainingSessionDetails(ctx, in.sessionID)
	if err != nil {
		if errors.Is(err, flow.ErrTargetNotFound) {
			return 0, nil, rep, toolMessage(fmt.Sprintf("No session with id %d.", in.sessionID))
		}
		return 0, nil, rep, err
	}
	ex, err := pickExercise(convert.FromWireSessionDetails(details), in.exerciseID)
	if err != nil {
		return 0, nil, rep, err
	}
	act, err := convert.SessionActivity(details, ex.ExerciseID)
	switch {
	case errors.Is(err, convert.ErrNoTrack):
		return 0, nil, rep, toolMessage(fmt.Sprintf(
			"Session %d has no GPS track for exercise %d (manually entered sessions and indoor sports have none).",
			in.sessionID, ex.ExerciseID))
	case errors.Is(err, convert.ErrNoUTCOffset):
		return 0, nil, rep, errors.New("this session has no UTC offset, so its times cannot be exported")
	case err != nil:
		return 0, nil, rep, err
	}
	clean, rep, err := policy.Sanitize(act)
	if err != nil {
		return 0, nil, rep, err // ErrNothingLeft reads "nothing left outside the privacy zones"
	}
	var buf bytes.Buffer
	if err := trackprivacy.WriteGPX(&buf, clean); err != nil {
		return 0, nil, rep, fmt.Errorf("write GPX: %w", err)
	}
	return ex.ExerciseID, buf.Bytes(), rep, nil
}

// deliverExport stores a sanitised GPX file and, with d.Dir set, writes a
// copy there.
func deliverExport(d ExportDeps, name string, gpx []byte) (exportFile, error) {
	e, err := d.Store.Put(name, gpxMIMEType, gpx)
	if err != nil {
		return exportFile{}, err
	}
	f := exportFile{
		Name:      name,
		MIMEType:  gpxMIMEType,
		SizeBytes: len(e.Data),
		SHA256:    e.SHA256,
		ExpiresAt: e.Expires.UTC().Format(time.RFC3339),
	}
	if d.BaseURL != "" {
		f.DownloadURL = strings.TrimRight(d.BaseURL, "/") + "/exports/" + e.ID + "/" + name
	}
	if d.Dir != "" {
		path := filepath.Join(d.Dir, name)
		if err := writeFile0600(path, gpx); err != nil {
			return exportFile{}, err
		}
		f.Path = path
	}
	return f, nil
}

// writeFile0600 writes data to path with mode 0600 via a temporary file in the
// same directory and a rename, so a reader never sees a partial file and an
// existing file's looser mode is not kept.
func writeFile0600(path string, data []byte) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".export-*.tmp") // created 0600
	if err != nil {
		return fmt.Errorf("write export file: %w", err)
	}
	_, werr := tmp.Write(data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("write export file: %w", err)
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name())
		return fmt.Errorf("write export file: %w", err)
	}
	return nil
}

// exportSummary is the text block of a successful export.
func exportSummary(p sessionExport) string {
	r, f := p.Report, p.File
	m := func(v float64) string { return strconv.FormatFloat(v, 'f', -1, 64) }
	zones := "none"
	if len(r.ZonesHit) > 0 {
		zones = strings.Join(r.ZonesHit, ", ")
	}
	loop := "not applicable"
	if r.LoopAttempted {
		loop = "no"
		if r.LoopClosed {
			loop = "yes"
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Exported session %d as %s (%d bytes): %d of %d points kept, %s m of %s m. Zones removed: %s. Loop closed: %s.",
		p.SessionID, f.Name, f.SizeBytes, r.PointsOut, r.PointsIn, m(r.DistanceOutM), m(r.DistanceInM), zones, loop)
	if f.DownloadURL != "" {
		fmt.Fprintf(&b, " Download with: curl -fsSLo %s '%s' — the link expires at %s.", f.Name, f.DownloadURL, f.ExpiresAt)
	}
	if f.Path != "" {
		fmt.Fprintf(&b, " Also written to %s.", f.Path)
	}
	return b.String()
}

// RegisterExportTool registers export_training_session_gpx. Call it only when
// a privacy policy is loaded.
func RegisterExportTool(s *server.MCPServer, fc *flow.Client, d ExportDeps) {
	s.AddTool(mcpgo.NewTool("export_training_session_gpx",
		mcpgo.WithDescription(exportToolDescription),
		mcpgo.WithInteger("session_id", mcpgo.Required(), mcpgo.Min(1),
			mcpgo.Description("Numeric session id from list_training_sessions.")),
		mcpgo.WithInteger("exercise_id", mcpgo.Min(1),
			mcpgo.Description("Exercise of a multi-sport session (default: the first).")),
	), withLogging("export_training_session_gpx", ExportTrainingSessionGPXHandler(fc, d)))
}

const exportToolDescription = "Export a completed session's GPS track as a privacy-sanitised GPX file, for " +
	"uploading to another platform (Strava, Komoot, a club site). Read-only towards Polar Flow.\n\n" +
	"What is removed: every point inside one of the server's privacy zones — at the start, at the end " +
	"and wherever the activity passes through a zone mid-way (the track is split there) — and the sensor " +
	"channels the server policy does not keep (by default heart rate, cadence and power are stripped; " +
	"elevation is kept). When the activity starts and ends in the same zone (a loop from home), the " +
	"loop is closed by joining recorded points just outside the zone; if no such pair exists it is " +
	"trimmed instead. No point is ever invented. The policy — zones, kept sensors, loop handling, start " +
	"time rounding — is configured on the server and cannot be seen or changed from this call; the " +
	"result never contains zone coordinates.\n\n" +
	"Result: file {name, mime_type, size_bytes, sha256 (hex), expires_at (ISO 8601 UTC), download_url " +
	"and/or path} and report {points_in, points_out (GPS points before/after), distance_in_m, " +
	"distance_out_m (metres; out = within kept segments only), duration_in_s, duration_out_s (seconds), " +
	"zones_hit (names of the zones that removed something), head_trimmed_m, tail_trimmed_m (metres cut " +
	"from the start / end), interior_cuts (mid-activity zone passes cut), loop_attempted, loop_closed, " +
	"stripped (sensor channels removed: hr, cadence, power, elevation), start_shift_s (seconds the times " +
	"were shifted by start rounding, ≤ 0)}.\n\n" +
	"Delivery: the file itself is never returned inline. download_url is fetched with a plain HTTP GET " +
	"(e.g. curl -fsSLo <name> '<download_url>'), needs no credentials, can be fetched more than once, " +
	"and stops working at expires_at; path is set when the server also writes the file to its export " +
	"directory. Sessions without GPS (manual entries, indoor sports) cannot be exported.\n\n" +
	"Example — export the first exercise of a recorded run: {\"session_id\": 9000000001}"
