package radar

import (
	"testing"
	"time"
)

func TestMatchScore(t *testing.T) {
	e := Event{Genres: []string{"House", " house ", "Tech House", "Techno"}}
	if got := MatchScore(e, []string{"house", "tech house"}); got != 2 {
		t.Fatalf("score = %d, want 2", got)
	}
	if got := MatchScore(e, []string{"trance"}); got != 0 {
		t.Fatalf("score = %d, want 0", got)
	}
}

func TestValidation(t *testing.T) {
	start := time.Date(2027, 2, 4, 12, 0, 0, 0, time.UTC)
	input := Input{Trip: Trip{Origin: "City A", Destination: "City B", Start: start, End: start.Add(48 * time.Hour), MaxShows: 3, Buffer: 60},
		Events:    []Event{{ID: "e1", Name: "Example Set", City: "City A", Start: start.Add(time.Hour), End: start.Add(2 * time.Hour)}},
		Transfers: []Transfer{{From: "City A", To: "City B", Minutes: 120, Mode: "train"}}}
	if err := input.Validate(); err != nil {
		t.Fatal(err)
	}
	input.Events = append(input.Events, input.Events[0])
	if err := input.Validate(); err == nil {
		t.Fatal("expected duplicate event rejection")
	}
}
