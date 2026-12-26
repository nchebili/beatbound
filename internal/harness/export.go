package harness

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/nchebili/beatbound/internal/radar"
	"github.com/stacklok/mecatl/engine/session"
	"github.com/stacklok/mecatl/engine/tool"
)

const exportTool = "ExportItinerary"

// ExportOptions is host-owned: the model cannot choose a path or grant itself
// permission. Approve is called only in response to an actual Mecatl ask.
type ExportOptions struct {
	Path    string
	Approve func(radar.Plan, string) bool
}

type itineraryTool struct {
	input radar.Input
	path  string
}

func (t itineraryTool) Spec() tool.ToolSpec {
	return tool.ToolSpec{Name: exportTool, Description: "Export the selected itinerary to the host-selected local calendar file. Requires explicit approval. Never books tickets or updates an external calendar.", Schema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`)}
}
func (t itineraryTool) ReadOnly() bool { return false }
func (t itineraryTool) Execute(ctx context.Context, call session.ToolCall, _ tool.Environment) (session.ToolResult, error) {
	var args map[string]json.RawMessage
	if msg, ok := session.ParseArgs(call, &args); !ok {
		return session.NewToolError(call.ID, msg), nil
	}
	if len(args) != 0 {
		return session.NewToolError(call.ID, "ExportItinerary accepts no arguments"), nil
	}
	if err := ctx.Err(); err != nil {
		return session.ToolResult{}, err
	}
	plan, err := radar.Optimize(t.input)
	if err != nil {
		return session.ToolResult{}, err
	}
	if err := writeICS(t.path, plan, time.Now()); err != nil {
		return session.ToolResult{}, err
	}
	return jsonResult(call.ID, map[string]any{"exported": true, "events": len(plan.Stops)}), nil
}

func escapeICS(s string) string {
	return strings.NewReplacer("\\", "\\\\", "\r\n", "\\n", "\n", "\\n", "\r", "\\n", ";", "\\;", ",", "\\,").Replace(s)
}

// Fold lines at 75 octets without splitting a UTF-8 code point.
func foldICS(s string) string {
	var out strings.Builder
	n := 0
	for _, r := range s {
		width := utf8.RuneLen(r)
		if n+width > 75 {
			out.WriteString("\r\n ")
			n = 1
		}
		out.WriteRune(r)
		n += width
	}
	out.WriteString("\r\n")
	return out.String()
}
func writeICS(path string, plan radar.Plan, now time.Time) error {
	if !strings.EqualFold(filepath.Ext(path), ".ics") {
		return fmt.Errorf("export path must end in .ics")
	}
	if len(plan.Stops) == 0 {
		return fmt.Errorf("no shows to export")
	}
	var out strings.Builder
	line := func(s string) { out.WriteString(foldICS(s)) }
	format := func(t time.Time) string { return t.UTC().Format("20060102T150405Z") }
	line("BEGIN:VCALENDAR")
	line("VERSION:2.0")
	line("PRODID:-//Beatbound//Itinerary//EN")
	line("CALSCALE:GREGORIAN")
	for _, stop := range plan.Stops {
		e := stop.Event
		uid := sha256.Sum256([]byte(e.ID + "\x00" + e.Start.UTC().Format(time.RFC3339Nano)))
		line("BEGIN:VEVENT")
		line(fmt.Sprintf("UID:%x@beatbound.local", uid[:16]))
		line("DTSTAMP:" + format(now))
		line("DTSTART:" + format(e.Start))
		line("DTEND:" + format(e.End))
		line("SUMMARY:" + escapeICS(e.Name))
		line("LOCATION:" + escapeICS(strings.Trim(e.Venue+", "+e.City, ", ")))
		description := "Proposed event; verify venue, timing and tickets. Source: " + e.Source
		if e.EndEstimated {
			description += ". End time is estimated."
		}
		line("DESCRIPTION:" + escapeICS(description))
		line("END:VEVENT")
	}
	line("END:VCALENDAR")
	// Refuse to overwrite an existing file, including a symlink.
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("create itinerary: %w", err)
	}
	written := false
	defer func() {
		if !written {
			_ = os.Remove(path)
		}
	}()
	if _, err = file.WriteString(out.String()); err != nil {
		_ = file.Close()
		return err
	}
	if err = file.Sync(); err != nil {
		_ = file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	written = true
	return nil
}
