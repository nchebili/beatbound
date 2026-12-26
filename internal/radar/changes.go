package radar

import (
	"fmt"
	"slices"
)

// DescribeChanges compares completed plans against the refreshed catalog. It
// reports observed differences without inventing a reason for a venue's changes.
func DescribeChanges(previous, current Plan, events []Event) []string {
	old := make(map[string]Stop, len(previous.Stops))
	next := make(map[string]Stop, len(current.Stops))
	available := make(map[string]Event, len(events))
	for _, stop := range previous.Stops {
		old[stop.Event.ID] = stop
	}
	for _, stop := range current.Stops {
		next[stop.Event.ID] = stop
	}
	for _, e := range events {
		available[e.ID] = e
	}
	var changes []string
	for _, stop := range previous.Stops {
		updated, stillSelected := next[stop.Event.ID]
		if !stillSelected {
			if _, exists := available[stop.Event.ID]; !exists {
				changes = append(changes, fmt.Sprintf("Removed %s: not in refreshed event input.", stop.Event.Name))
			} else {
				changes = append(changes, fmt.Sprintf("Removed %s: another feasible route now ranks higher or this show no longer fits.", stop.Event.Name))
			}
			continue
		}
		if !sameEvent(stop.Event, updated.Event) {
			changes = append(changes, fmt.Sprintf("Updated %s: event details changed.", updated.Event.Name))
		}
		if stop.Score != updated.Score {
			changes = append(changes, fmt.Sprintf("Updated %s: match points %d → %d.", updated.Event.Name, stop.Score, updated.Score))
		}
		if !sameJourney(stop.Inbound, updated.Inbound) {
			changes = append(changes, fmt.Sprintf("Updated transfer to %s.", updated.Event.Name))
		}
	}
	for _, stop := range current.Stops {
		if _, exists := old[stop.Event.ID]; !exists {
			changes = append(changes, fmt.Sprintf("Added %s (+%d match points).", stop.Event.Name, stop.Score))
		}
	}
	if !sameJourney(previous.Return, current.Return) {
		changes = append(changes, "Return journey changed.")
	}
	if previous.Score != current.Score || previous.TravelMinutes != current.TravelMinutes {
		changes = append(changes, fmt.Sprintf("Match score %d → %d; estimated travel %d → %d min.", previous.Score, current.Score, previous.TravelMinutes, current.TravelMinutes))
	}
	if len(changes) == 0 {
		return []string{"No itinerary changes."}
	}
	return changes
}

// Compare times by instant, not their internal time.Location representation.
// Treat an absent optional list and an empty one as the same metadata.
func sameEvent(a, b Event) bool {
	return a.ID == b.ID && a.Name == b.Name && a.City == b.City &&
		a.Venue == b.Venue && a.Source == b.Source && a.EndEstimated == b.EndEstimated &&
		a.Start.Equal(b.Start) && a.End.Equal(b.End) &&
		slices.Equal(a.Genres, b.Genres) && slices.Equal(a.Artists, b.Artists)
}

func sameJourney(a, b Journey) bool {
	return a.Minutes == b.Minutes && slices.Equal(a.Legs, b.Legs)
}
