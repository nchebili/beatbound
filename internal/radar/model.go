package radar

import (
	"fmt"
	"strings"
	"time"
)

type Event struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	City         string    `json:"city"`
	Venue        string    `json:"venue"`
	Start        time.Time `json:"start"`
	End          time.Time `json:"end"`
	EndEstimated bool      `json:"endEstimated,omitempty"`
	Genres       []string  `json:"genres"`
	Artists      []string  `json:"artists,omitempty"`
	Source       string    `json:"source,omitempty"`
}

// A transfer represents an available option supplied by the traveler or a
// routing source. Its duration is not a promise of a particular departure.
type Transfer struct {
	From    string `json:"from"`
	To      string `json:"to"`
	Minutes int    `json:"minutes"`
	Mode    string `json:"mode"`
}

type Trip struct {
	Origin      string    `json:"origin"`
	Destination string    `json:"destination"`
	Start       time.Time `json:"start"`
	End         time.Time `json:"end"`
	Genres      []string  `json:"genres"`
	Artists     []string  `json:"artists,omitempty"`
	Venues      []string  `json:"venues,omitempty"`
	MaxShows    int       `json:"maxShows"`
	Buffer      int       `json:"bufferMinutes"`
	RestMinutes int       `json:"restMinutes"`
}

type Input struct {
	Trip      Trip       `json:"trip"`
	Events    []Event    `json:"events"`
	Transfers []Transfer `json:"transfers"`
}

func (input Input) Validate() error {
	t := input.Trip
	if strings.TrimSpace(t.Origin) == "" || strings.TrimSpace(t.Destination) == "" || t.Start.IsZero() || !t.End.After(t.Start) {
		return fmt.Errorf("trip requires origin, destination and a valid time range")
	}
	if t.MaxShows < 1 || t.MaxShows > 20 || t.Buffer < 0 || t.Buffer > 24*60 || t.RestMinutes < 0 || t.RestMinutes > 24*60 {
		return fmt.Errorf("maxShows must be 1–20; buffer and rest must be 0–1440 minutes")
	}
	if len(input.Events) > 500 || len(input.Transfers) > 1000 {
		return fmt.Errorf("too many events or transfers")
	}
	ids := map[string]bool{}
	for _, e := range input.Events {
		if strings.TrimSpace(e.ID) == "" || strings.TrimSpace(e.Name) == "" || strings.TrimSpace(e.City) == "" || e.Start.IsZero() || !e.End.After(e.Start) {
			return fmt.Errorf("invalid event %q", e.ID)
		}
		if ids[e.ID] {
			return fmt.Errorf("duplicate event %q", e.ID)
		}
		ids[e.ID] = true
	}
	for _, edge := range input.Transfers {
		if strings.TrimSpace(edge.From) == "" || strings.TrimSpace(edge.To) == "" || normalize(edge.From) == normalize(edge.To) || edge.Minutes < 1 || edge.Minutes > 7*24*60 {
			return fmt.Errorf("invalid transfer from %q to %q", edge.From, edge.To)
		}
	}
	return nil
}

func normalize(s string) string {
	return strings.ToLower(strings.TrimSpace(s))
}

func MatchScore(event Event, preferences []string) int {
	desired := map[string]bool{}
	for _, g := range preferences {
		desired[normalize(g)] = true
	}
	if len(desired) == 0 {
		return 1
	}
	seen := map[string]bool{}
	score := 0
	for _, g := range event.Genres {
		name := normalize(g)
		if desired[name] && !seen[name] {
			score++
			seen[name] = true
		}
	}
	return score
}
