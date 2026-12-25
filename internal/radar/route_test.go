package radar

import (
	"testing"
	"time"
)

func instant(value string) time.Time {
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		panic(err)
	}
	return t
}

func TestOptimizeOvernightRestAndPreferences(t *testing.T) {
	trip := Trip{Origin: "A", Destination: "A",
		Start: instant("2027-02-05T18:00:00-05:00"), End: instant("2027-02-07T18:00:00-05:00"),
		Genres: []string{"deep house"}, Artists: []string{"Favorite"}, MaxShows: 3, Buffer: 30, RestMinutes: 480}
	input := Input{Trip: trip,
		Events: []Event{
			{ID: "late", Name: "Late set", City: "B", Start: instant("2027-02-05T23:00:00-05:00"), End: instant("2027-02-06T06:00:00-05:00"), Genres: []string{"deep house"}, Artists: []string{"Favorite"}},
			{ID: "early", Name: "Early show", City: "A", Start: instant("2027-02-06T20:00:00Z"), End: instant("2027-02-06T22:00:00Z"), Genres: []string{"deep house"}, Artists: []string{"Favorite"}},
			{ID: "second", Name: "Evening set", City: "A", Start: instant("2027-02-06T23:00:00-05:00"), End: instant("2027-02-07T01:00:00-05:00"), Genres: []string{"deep house"}},
		},
		Transfers: []Transfer{{From: "A", To: "B", Minutes: 120}, {From: "B", To: "A", Minutes: 120}},
	}
	plan, err := Optimize(input)
	if err != nil {
		t.Fatal(err)
	}
	// The two favorite sets conflict after rest and travel, while the
	// overnight set plus the following evening set is feasible.
	if len(plan.Stops) != 2 || plan.Stops[0].Event.ID != "late" || plan.Stops[1].Event.ID != "second" || plan.Score != 4 || plan.TravelMinutes != 240 {
		t.Fatalf("unexpected plan: %+v", plan)
	}
	// Drop the later show, isolating the two conflicting favorite sets.
	input.Events = input.Events[:2]
	plan, err = Optimize(input)
	if err != nil || len(plan.Stops) != 1 || plan.Stops[0].Event.ID != "early" {
		t.Fatalf("expected early only, got %+v, %v", plan, err)
	}
}

func TestBufferPerLegFindsFeasibleDirectRoute(t *testing.T) {
	start := instant("2027-02-05T12:00:00Z")
	input := Input{Trip: Trip{Origin: "A", Destination: "C", Start: start,
		End: start.Add(130 * time.Minute), MaxShows: 1, Buffer: 30},
		Transfers: []Transfer{{From: "A", To: "B", Minutes: 40}, {From: "B", To: "C", Minutes: 40}, {From: "A", To: "C", Minutes: 95}},
	}
	plan, err := Optimize(input)
	if err != nil || len(plan.Return.Legs) != 1 || plan.Return.Minutes != 95 {
		t.Fatalf("direct route should beat buffered connection: %+v, %v", plan, err)
	}
	input.Trip.Origin, input.Trip.Destination = "C", "A"
	if _, err := Optimize(input); err == nil {
		t.Fatal("reverse travel should be unreachable")
	}
}

func TestReturnConstraintAndShowLimit(t *testing.T) {
	start := instant("2027-02-05T12:00:00Z")
	input := Input{Trip: Trip{Origin: "A", Destination: "A", Start: start,
		End: start.Add(24 * time.Hour), MaxShows: 1, RestMinutes: 120},
		Events: []Event{
			{ID: "1", Name: "First", City: "A", Start: start.Add(time.Hour), End: start.Add(2 * time.Hour)},
			{ID: "2", Name: "Second", City: "A", Start: start.Add(5 * time.Hour), End: start.Add(6 * time.Hour)},
			{ID: "3", Name: "Stranded", City: "B", Start: start.Add(20 * time.Hour), End: start.Add(21 * time.Hour)},
		}, Transfers: []Transfer{{From: "A", To: "B", Minutes: 30}},
	}
	plan, err := Optimize(input)
	if err != nil || len(plan.Stops) != 1 || plan.Stops[0].Event.ID != "1" {
		t.Fatalf("unexpected limited plan %+v, %v", plan, err)
	}
	input.Trip.MaxShows = 3
	plan, err = Optimize(input)
	if err != nil || len(plan.Stops) != 2 || plan.Stops[1].Event.ID != "2" {
		t.Fatalf("unexpected expanded plan %+v, %v", plan, err)
	}
}

func TestOptimizeUsesDirectedConnectionAndFavoriteVenue(t *testing.T) {
	start := instant("2027-02-05T12:00:00Z")
	input := Input{Trip: Trip{Origin: " A ", Destination: "C", Start: start,
		End: start.Add(12 * time.Hour), MaxShows: 2, Buffer: 15, RestMinutes: 60, Venues: []string{"favorite room"}},
		Events: []Event{
			{ID: "1", Name: "Favorite", City: "B", Venue: "Favorite Room", Start: start.Add(2 * time.Hour), End: start.Add(3 * time.Hour)},
			{ID: "2", Name: "Other", City: "A", Venue: "Other Room", Start: start.Add(time.Hour), End: start.Add(2 * time.Hour)},
		}, Transfers: []Transfer{
			{From: "A", To: "B", Minutes: 45, Mode: "train"},
			{From: "B", To: "D", Minutes: 60, Mode: "train"},
			{From: "D", To: "C", Minutes: 20, Mode: "bus"},
		},
	}
	plan, err := Optimize(input)
	if err != nil || len(plan.Stops) != 1 || plan.Stops[0].Event.ID != "1" || len(plan.Return.Legs) != 2 || plan.TravelMinutes != 125 {
		t.Fatalf("unexpected plan %+v, %v", plan, err)
	}
}
