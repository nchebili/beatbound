package harness

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/nchebili/beatbound/internal/radar"
)

func TestWriteCalendarText(t *testing.T) {
	path := filepath.Join(t.TempDir(), "itinerary.ics")
	start := time.Date(2027, 2, 5, 23, 0, 0, 0, time.FixedZone("EST", -5*3600))
	e := radar.Event{ID: "a", Name: "House, R&B; " + strings.Repeat("é", 80) + "\nBEGIN:VEVENT", City: "New York", Start: start, End: start.Add(7 * time.Hour)}
	plan := radar.Plan{Stops: []radar.Stop{{Event: e}}}
	if err := writeICS(path, plan, start); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(raw), "\r\n") {
		if len(line) > 75 || !utf8.ValidString(line) {
			t.Fatalf("invalid folded line: %q", line)
		}
	}
	unfolded := strings.ReplaceAll(string(raw), "\r\n ", "")
	if !strings.Contains(unfolded, "SUMMARY:House\\, R&B\\; ") || !strings.Contains(unfolded, "\\nBEGIN:VEVENT") || strings.Count(string(raw), "\r\nBEGIN:VEVENT\r\n") != 1 {
		t.Fatalf("event text escaped incorrectly: %q", unfolded)
	}
}
