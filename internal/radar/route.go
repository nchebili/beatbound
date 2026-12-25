package radar

import (
	"container/heap"
	"fmt"
	"sort"
	"time"
)

// Journey uses supplied transfer durations. It does not represent live
// departure availability, fares, or reservations.
type Journey struct {
	Minutes int        `json:"minutes"`
	Legs    []Transfer `json:"legs"`
}

type Stop struct {
	Event   Event   `json:"event"`
	Score   int     `json:"score"`
	Inbound Journey `json:"inbound"`
}

type Plan struct {
	Stops         []Stop  `json:"stops"`
	Return        Journey `json:"return"`
	Score         int     `json:"score"`
	TravelMinutes int     `json:"travelMinutes"`
}

type routeGraph struct {
	edges  map[string][]Transfer
	cache  map[string]shortestTree
	buffer int
}

func newGraph(transfers []Transfer, buffer int) *routeGraph {
	g := &routeGraph{edges: map[string][]Transfer{}, cache: map[string]shortestTree{}, buffer: buffer}
	for _, edge := range transfers {
		from := normalize(edge.From)
		g.edges[from] = append(g.edges[from], edge)
	}
	// Break equal-duration ties deterministically.
	for city := range g.edges {
		sort.SliceStable(g.edges[city], func(i, j int) bool {
			a, b := g.edges[city][i], g.edges[city][j]
			if normalize(a.To) != normalize(b.To) {
				return normalize(a.To) < normalize(b.To)
			}
			if a.Minutes != b.Minutes {
				return a.Minutes < b.Minutes
			}
			return a.Mode < b.Mode
		})
	}
	return g
}

type hop struct {
	city string
	cost int
}
type queue []hop

func (q queue) Len() int { return len(q) }
func (q queue) Less(i, j int) bool {
	if q[i].cost == q[j].cost {
		return q[i].city < q[j].city
	}
	return q[i].cost < q[j].cost
}
func (q queue) Swap(i, j int) { q[i], q[j] = q[j], q[i] }
func (q *queue) Push(x any)   { *q = append(*q, x.(hop)) }
func (q *queue) Pop() any {
	old := *q
	x := old[len(old)-1]
	*q = old[:len(old)-1]
	return x
}

type shortestTree struct {
	distance map[string]int
	previous map[string]Transfer
}

// Cache distances and predecessor edges, not every full path.
func (g *routeGraph) tree(from string) shortestTree {
	from = normalize(from)
	if tree, ok := g.cache[from]; ok {
		return tree
	}
	dist := map[string]int{from: 0}
	previous := map[string]Transfer{}
	q := &queue{{city: from}}
	heap.Init(q)
	for q.Len() > 0 {
		h := heap.Pop(q).(hop)
		if dist[h.city] != h.cost {
			continue
		}
		for _, edge := range g.edges[h.city] {
			next := normalize(edge.To)
			cost := h.cost + edge.Minutes + g.buffer
			if d, ok := dist[next]; ok && d <= cost {
				continue
			}
			dist[next] = cost
			previous[next] = edge
			heap.Push(q, hop{next, cost})
		}
	}
	tree := shortestTree{dist, previous}
	g.cache[from] = tree
	return tree
}

func (g *routeGraph) duration(from, to string) (int, bool) {
	tree := g.tree(from)
	minutes, ok := tree.distance[normalize(to)]
	return minutes, ok
}

// Reconstruct only the legs actually selected by the optimizer.
func (g *routeGraph) journey(from, to string) Journey {
	from, to = normalize(from), normalize(to)
	tree := g.tree(from)
	j := Journey{Legs: []Transfer{}}
	for cur := to; cur != from; {
		edge := tree.previous[cur]
		j.Legs = append(j.Legs, edge)
		j.Minutes += edge.Minutes
		cur = normalize(edge.From)
	}
	for i, k := 0, len(j.Legs)-1; i < k; i, k = i+1, k-1 {
		j.Legs[i], j.Legs[k] = j.Legs[k], j.Legs[i]
	}
	return j
}

// Artists count twice and favorite venues count once, in addition to genres.
// With no preferences, each eligible show counts once.
func ShowScore(event Event, trip Trip) int {
	if len(trip.Genres) == 0 && len(trip.Artists) == 0 && len(trip.Venues) == 0 {
		return 1
	}
	score := 0
	if len(trip.Genres) > 0 {
		score += MatchScore(event, trip.Genres)
	}
	if len(trip.Artists) > 0 {
		score += 2 * MatchScore(Event{Genres: event.Artists}, trip.Artists)
	}
	if len(trip.Venues) > 0 {
		score += MatchScore(Event{Genres: []string{event.Venue}}, trip.Venues)
	}
	return score
}

type candidate struct {
	event Event
	score int
}
type state struct {
	possible      bool
	score, travel int
	previous      int
}

func better(score, travel int, old state) bool {
	return !old.possible || score > old.score || (score == old.score && travel < old.travel)
}

func minutes(n int) time.Duration {
	return time.Duration(n) * time.Minute
}

// Optimize maximizes matched preferences then minimizes buffered travel time. Events
// are compared as instants even when their original UTC offsets differ.
// Rest is uninterrupted: each show ends, the traveler rests, then transfers.
// The plan must also fit the rest and return journey within the trip window.
func Optimize(input Input) (Plan, error) {
	if err := input.Validate(); err != nil {
		return Plan{}, err
	}
	t := input.Trip
	g := newGraph(input.Transfers, t.Buffer)
	rest := time.Duration(t.RestMinutes) * time.Minute
	events := []candidate{}
	for _, e := range input.Events {
		score := ShowScore(e, t)
		if score > 0 && !e.Start.Before(t.Start) && !e.End.After(t.End) {
			events = append(events, candidate{e, score})
		}
	}
	sort.Slice(events, func(i, j int) bool {
		if events[i].event.Start.Equal(events[j].event.Start) {
			return events[i].event.ID < events[j].event.ID
		}
		return events[i].event.Start.Before(events[j].event.Start)
	})

	// Dynamic programming over the chronological event DAG, one layer per
	// show count; retain the best prefix ending at each event and count.
	dp := make([][]state, len(events))
	for i := range dp {
		dp[i] = make([]state, t.MaxShows+1)
	}
	best := state{}
	bestIndex, bestCount := -1, 0
	if direct, ok := g.duration(t.Origin, t.Destination); ok && !t.Start.Add(minutes(direct)).After(t.End) {
		best = state{possible: true, travel: direct}
	}
	for i, cur := range events {
		if inbound, ok := g.duration(t.Origin, cur.event.City); ok && !t.Start.Add(minutes(inbound)).After(cur.event.Start) {
			dp[i][1] = state{true, cur.score, inbound, -1}
		}
		for j := 0; j < i; j++ {
			prev := events[j].event
			inbound, ok := g.duration(prev.City, cur.event.City)
			if !ok || prev.End.Add(rest+minutes(inbound)).After(cur.event.Start) {
				continue
			}
			for count := 2; count <= t.MaxShows; count++ {
				p := dp[j][count-1]
				if !p.possible {
					continue
				}
				score, travel := p.score+cur.score, p.travel+inbound
				if better(score, travel, dp[i][count]) {
					dp[i][count] = state{true, score, travel, j}
				}
			}
		}
		back, ok := g.duration(cur.event.City, t.Destination)
		if !ok || cur.event.End.Add(rest+minutes(back)).After(t.End) {
			continue
		}
		for count := 1; count <= t.MaxShows; count++ {
			p := dp[i][count]
			if p.possible && better(p.score, p.travel+back, best) {
				best = state{possible: true, score: p.score, travel: p.travel + back}
				bestIndex, bestCount = i, count
			}
		}
	}
	if !best.possible {
		return Plan{}, fmt.Errorf("no feasible route to destination within the trip window")
	}
	stops := make([]Stop, bestCount)
	for i, count := bestIndex, bestCount; count > 0; count-- {
		p := dp[i][count]
		from := t.Origin
		if p.previous >= 0 {
			from = events[p.previous].event.City
		}
		stops[count-1] = Stop{events[i].event, events[i].score, g.journey(from, events[i].event.City)}
		i = p.previous
	}
	from := t.Origin
	if bestIndex >= 0 {
		from = events[bestIndex].event.City
	}
	returnTrip := g.journey(from, t.Destination)
	travel := returnTrip.Minutes
	for _, stop := range stops {
		travel += stop.Inbound.Minutes
	}
	return Plan{Stops: stops, Return: returnTrip, Score: best.score, TravelMinutes: travel}, nil
}
