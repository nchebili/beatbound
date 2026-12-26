package radar

import (
	"strings"
	"testing"
	"time"
)

func TestChangesCompareEventInstants(t *testing.T) {
	start := time.Date(2027, 2, 5, 23, 0, 0, 0, time.FixedZone("EST", -5*3600))
	event := Event{ID: "show", Name: "Example", City: "New York", Start: start, End: start.Add(7 * time.Hour), Genres: []string{"house"}}
	previous := Plan{Stops: []Stop{{Event: event, Score: 1, Inbound: Journey{Legs: []Transfer{}}}}, Score: 1}
	// A source may switch between UTC and local offsets on refresh without
	// changing when a show starts or ends.
	event.Start, event.End = event.Start.UTC(), event.End.UTC()
	current := Plan{Stops: []Stop{{Event: event, Score: 1}}, Score: 1}
	changes := DescribeChanges(previous, current, []Event{event})
	if len(changes) != 1 || changes[0] != "No itinerary changes." {
		t.Fatalf("false itinerary change: %v", changes)
	}
	current.Stops[0].Event.End = event.End.Add(time.Hour)
	changes = DescribeChanges(previous, current, []Event{event})
	if !strings.Contains(strings.Join(changes, "\n"), "event details changed") {
		t.Fatalf("missed real end time change: %v", changes)
	}
}

func TestChangesReportRedistributedMatchPoints(t *testing.T) {
	a := Event{ID: "a", Name: "First"}
	b := Event{ID: "b", Name: "Second"}
	previous := Plan{Stops: []Stop{{Event: a, Score: 2}, {Event: b, Score: 1}}, Score: 3}
	current := Plan{Stops: []Stop{{Event: a, Score: 1}, {Event: b, Score: 2}}, Score: 3}
	changes := strings.Join(DescribeChanges(previous, current, []Event{a, b}), "\n")
	if !strings.Contains(changes, "First: match points 2 → 1") || !strings.Contains(changes, "Second: match points 1 → 2") {
		t.Fatalf("missing redistributed preferences: %s", changes)
	}
}
