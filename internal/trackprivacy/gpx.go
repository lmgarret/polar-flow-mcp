package trackprivacy

import (
	"bufio"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

const (
	gpxTimeLayout = "2006-01-02T15:04:05Z"
	gpxHeader     = `<?xml version="1.0" encoding="UTF-8"?>` + "\n" +
		`<gpx version="1.1" creator="trackprivacy" xmlns="http://www.topografix.com/GPX/1/1"` +
		` xmlns:gpxtpx="http://www.garmin.com/xmlschemas/TrackPointExtension/v1">` + "\n"
)

// WriteGPX writes a as a GPX 1.1 document with one track and one track
// segment per segment of a. It writes nothing beyond the model: no metadata,
// author, device or bounds. Times are written in UTC to the second, positions
// to 7 decimals, elevation to 0.1 m. Absent sensor values leave no trace. The
// output depends on a only.
func WriteGPX(w io.Writer, a Activity) error {
	bw := bufio.NewWriter(w)
	_, _ = bw.WriteString(gpxHeader + "  <trk>\n")
	writeTextElement(bw, "    ", "name", a.Name)
	writeTextElement(bw, "    ", "type", a.Sport)
	for i, pt := range a.Points {
		if i == 0 || pt.NewSegment {
			if i > 0 {
				_, _ = bw.WriteString("    </trkseg>\n")
			}
			_, _ = bw.WriteString("    <trkseg>\n")
		}
		writeTrackPoint(bw, pt)
	}
	if len(a.Points) > 0 {
		_, _ = bw.WriteString("    </trkseg>\n")
	}
	_, _ = bw.WriteString("  </trk>\n</gpx>\n")
	return bw.Flush()
}

// writeTextElement writes <name>text</name> on its own line, escaped, unless
// text is empty. Write errors are sticky in bw and surface at Flush.
func writeTextElement(bw *bufio.Writer, indent, name, text string) {
	if text == "" {
		return
	}
	_, _ = fmt.Fprintf(bw, "%s<%s>", indent, name)
	_ = xml.EscapeText(bw, []byte(text))
	_, _ = fmt.Fprintf(bw, "</%s>\n", name)
}

func writeTrackPoint(bw *bufio.Writer, pt Point) {
	_, _ = fmt.Fprintf(bw, "      <trkpt lat=\"%.7f\" lon=\"%.7f\">\n", pt.Lat, pt.Lon)
	if pt.EleM != nil {
		_, _ = fmt.Fprintf(bw, "        <ele>%.1f</ele>\n", *pt.EleM)
	}
	_, _ = fmt.Fprintf(bw, "        <time>%s</time>\n", pt.Time.UTC().Format(gpxTimeLayout))
	if pt.HR != nil || pt.Cadence != nil || pt.PowerW != nil {
		_, _ = bw.WriteString("        <extensions>\n")
		if pt.HR != nil || pt.Cadence != nil {
			_, _ = bw.WriteString("          <gpxtpx:TrackPointExtension>\n")
			writeIntElement(bw, "            ", "gpxtpx:hr", pt.HR)
			writeIntElement(bw, "            ", "gpxtpx:cad", pt.Cadence)
			_, _ = bw.WriteString("          </gpxtpx:TrackPointExtension>\n")
		}
		writeIntElement(bw, "          ", "power", pt.PowerW)
		_, _ = bw.WriteString("        </extensions>\n")
	}
	_, _ = bw.WriteString("      </trkpt>\n")
}

func writeIntElement(bw *bufio.Writer, indent, name string, v *int) {
	if v != nil {
		_, _ = fmt.Fprintf(bw, "%s<%s>%d</%s>\n", indent, name, *v, name)
	}
}

// ReadGPX reads the tracks of a GPX document: what WriteGPX produces plus
// common exports with several tracks and segments. Elements are matched by
// local name, so any namespace prefix works; heart rate and cadence come from
// a TrackPointExtension (hr, cad), power from a power element under the
// point's extensions. Every segment after the first, across all tracks,
// starts with a NewSegment point. Name and sport come from the first track
// that has them; document metadata is ignored. Times are converted to UTC,
// and a track point without a time is an error.
func ReadGPX(r io.Reader) (Activity, error) {
	g := gpxReader{dec: xml.NewDecoder(r)}
	if err := g.readRoot(); err != nil {
		return Activity{}, err
	}
	for {
		tok, err := g.dec.Token()
		if errors.Is(err, io.EOF) {
			return g.a, nil
		}
		if err != nil {
			return Activity{}, fmt.Errorf("gpx: %w", err)
		}
		if err := g.handle(tok); err != nil {
			return Activity{}, err
		}
	}
}

type gpxReader struct {
	dec    *xml.Decoder
	a      Activity
	stack  []string // local names of the open elements below <gpx>
	text   strings.Builder
	segs   int    // <trkseg> elements seen
	newSeg bool   // the next point starts a new segment
	pt     *Point // the open <trkpt>, if any
	hasT   bool   // the open <trkpt> has a <time>
}

func (g *gpxReader) readRoot() error {
	for {
		tok, err := g.dec.Token()
		if errors.Is(err, io.EOF) {
			return errors.New("gpx: empty document")
		}
		if err != nil {
			return fmt.Errorf("gpx: %w", err)
		}
		if se, ok := tok.(xml.StartElement); ok {
			if se.Name.Local != "gpx" {
				return fmt.Errorf("gpx: not a GPX document (root element <%s>)", se.Name.Local)
			}
			return nil
		}
	}
}

func (g *gpxReader) handle(tok xml.Token) error {
	switch t := tok.(type) {
	case xml.StartElement:
		g.text.Reset()
		g.stack = append(g.stack, t.Name.Local)
		return g.start(t)
	case xml.CharData:
		g.text.Write(t)
	case xml.EndElement:
		if len(g.stack) == 0 {
			return nil // </gpx>
		}
		err := g.end(t.Name.Local, strings.TrimSpace(g.text.String()))
		g.text.Reset()
		g.stack = g.stack[:len(g.stack)-1]
		return err
	}
	return nil
}

func (g *gpxReader) start(se xml.StartElement) error {
	switch se.Name.Local {
	case "trkseg":
		g.newSeg = g.segs > 0
		g.segs++
	case "trkpt":
		lat, err := floatAttr(se, "lat")
		if err != nil {
			return err
		}
		lon, err := floatAttr(se, "lon")
		if err != nil {
			return err
		}
		g.pt = &Point{Lat: lat, Lon: lon}
		g.hasT = false
	}
	return nil
}

func (g *gpxReader) end(local, text string) error {
	switch {
	case local == "trkpt":
		return g.endPoint()
	case g.pt != nil:
		return g.pointField(local, text)
	case g.parent() == "trk" && local == "name" && g.a.Name == "":
		g.a.Name = text
	case g.parent() == "trk" && local == "type" && g.a.Sport == "":
		g.a.Sport = text
	}
	return nil
}

// parent returns the local name of the parent of the element being closed.
func (g *gpxReader) parent() string {
	if len(g.stack) < 2 {
		return ""
	}
	return g.stack[len(g.stack)-2]
}

func (g *gpxReader) endPoint() error {
	if g.pt == nil {
		return nil
	}
	n := len(g.a.Points)
	if !g.hasT {
		return fmt.Errorf("gpx: track point %d has no time", n)
	}
	g.pt.NewSegment = g.newSeg && n > 0
	g.newSeg = false
	g.a.Points = append(g.a.Points, *g.pt)
	g.pt = nil
	return nil
}

func (g *gpxReader) pointField(local, text string) error {
	n := len(g.a.Points)
	switch local {
	case "time":
		t, err := time.Parse(time.RFC3339Nano, text)
		if err != nil {
			return fmt.Errorf("gpx: track point %d: invalid time %q", n, text)
		}
		g.pt.Time, g.hasT = t.UTC(), true
	case "ele":
		v, err := strconv.ParseFloat(text, 64)
		if err != nil {
			return fmt.Errorf("gpx: track point %d: invalid ele %q", n, text)
		}
		g.pt.EleM = &v
	case "hr", "cad", "power":
		v, err := strconv.Atoi(text)
		if err != nil {
			return fmt.Errorf("gpx: track point %d: invalid %s %q", n, local, text)
		}
		*g.sensor(local) = &v
	}
	return nil
}

func (g *gpxReader) sensor(local string) **int {
	switch local {
	case "hr":
		return &g.pt.HR
	case "cad":
		return &g.pt.Cadence
	default:
		return &g.pt.PowerW
	}
}

func floatAttr(se xml.StartElement, name string) (float64, error) {
	for _, a := range se.Attr {
		if a.Name.Local == name {
			v, err := strconv.ParseFloat(a.Value, 64)
			if err != nil {
				return 0, fmt.Errorf("gpx: track point: invalid %s %q", name, a.Value)
			}
			return v, nil
		}
	}
	return 0, fmt.Errorf("gpx: track point without %s", name)
}
