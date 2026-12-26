// Package discovery converts official public event metadata into a local radar catalog.
package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/nchebili/beatbound/internal/radar"
)

const endpoint = "https://app.ticketmaster.com/discovery/v2/events.json"

type Options struct {
	Cities       []string
	Keyword      string
	EstimatedEnd time.Duration // Zero skips shows without an explicit end time.
}

type Result struct {
	Events  []radar.Event
	Skipped int
}

type named struct{ Name string }
type apiEvent struct {
	ID, Name, URL string
	Test          bool
	Dates         struct {
		Start struct {
			DateTime                                  time.Time
			DateTBD, DateTBA, TimeTBA, NoSpecificTime bool
		}
		End struct {
			DateTime    time.Time
			Approximate bool
		}
		Timezone string
		Status   struct{ Code string }
	}
	Classifications []struct {
		Genre, SubGenre named
	}
	Embedded struct {
		Venues []struct {
			Name    string
			City    named
			Country struct{ CountryCode string }
		}
		Attractions []named
	} `json:"_embedded"`
}

type page struct {
	Embedded struct{ Events []apiEvent } `json:"_embedded"`
	Page     *struct{ TotalPages, TotalElements, Number int }
}

// Fetch uses the documented Discovery endpoint, only when the caller supplies
// a key. It returns a complete snapshot or an error, never a partial refresh.
// The response isn't passed to the model; only selected public metadata is used.
func Fetch(ctx context.Context, client *http.Client, key string, trip radar.Trip, opts Options) (Result, error) {
	if strings.TrimSpace(key) == "" {
		return Result{}, fmt.Errorf("set TICKETMASTER_API_KEY")
	}
	if len(opts.Cities) == 0 || len(opts.Cities) > 10 || opts.EstimatedEnd < 0 || opts.EstimatedEnd > 24*time.Hour || trip.Start.IsZero() || !trip.End.After(trip.Start) {
		return Result{}, fmt.Errorf("provide 1–10 cities, a valid trip window, and an optional duration up to 24h")
	}
	if client == nil {
		client = &http.Client{}
	}
	// Copy the client so a redirect can never forward the query credential.
	safe := *client
	safe.Timeout = 15 * time.Second
	safe.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	out := Result{Events: []radar.Event{}}
	seenCity, seenEvent := map[string]bool{}, map[string]bool{}
	for _, city := range opts.Cities {
		city = strings.TrimSpace(city)
		if city == "" {
			return Result{}, fmt.Errorf("city cannot be blank")
		}
		canonical := strings.ToLower(city)
		if seenCity[canonical] {
			continue
		}
		seenCity[canonical] = true
		for n := 0; ; n++ {
			q := url.Values{
				"apikey": {key}, "city": {city}, "countryCode": {"US"}, "classificationName": {"music"},
				"startDateTime": {trip.Start.UTC().Format("2006-01-02T15:04:05Z")},
				"endDateTime":   {trip.End.UTC().Format("2006-01-02T15:04:05Z")},
				"includeTBA":    {"no"}, "includeTBD": {"no"}, "size": {"100"}, "page": {strconv.Itoa(n)},
				"sort": {"date,asc"},
			}
			if opts.Keyword != "" {
				q.Set("keyword", opts.Keyword)
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint+"?"+q.Encode(), nil)
			if err != nil {
				return Result{}, fmt.Errorf("could not prepare Discovery request")
			}
			resp, err := safe.Do(req)
			if err != nil {
				return Result{}, fmt.Errorf("Discovery request failed for %s", city)
			}
			body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20+1))
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return Result{}, fmt.Errorf("Discovery returned HTTP %d for %s", resp.StatusCode, city)
			}
			if err != nil || len(body) > 4<<20 {
				return Result{}, fmt.Errorf("could not read Discovery response for %s", city)
			}
			var p page
			if json.Unmarshal(body, &p) != nil || p.Page == nil || p.Page.Number != n || p.Page.TotalPages < 0 || p.Page.TotalPages > 5 || (p.Page.TotalElements > 0 && len(p.Embedded.Events) == 0) {
				return Result{}, fmt.Errorf("incomplete or oversized Discovery results for %s; try a narrower window or keyword", city)
			}
			for _, raw := range p.Embedded.Events {
				e, ok := convert(raw, city, trip, opts.EstimatedEnd)
				if !ok {
					out.Skipped++
					continue
				}
				if !seenEvent[e.ID] {
					out.Events = append(out.Events, e)
					seenEvent[e.ID] = true
				}
			}
			if len(out.Events) > 500 {
				return Result{}, fmt.Errorf("more than 500 events; narrow the query")
			}
			if n+1 >= p.Page.TotalPages {
				break
			}
		}
	}
	sort.Slice(out.Events, func(i, j int) bool {
		a, b := out.Events[i], out.Events[j]
		if a.Start.Equal(b.Start) {
			return a.ID < b.ID
		}
		return a.Start.Before(b.Start)
	})
	return out, nil
}

func convert(raw apiEvent, city string, trip radar.Trip, duration time.Duration) (radar.Event, bool) {
	if raw.Test || raw.ID == "" || raw.Name == "" || raw.Dates.Start.DateTime.IsZero() ||
		raw.Dates.Start.DateTBD || raw.Dates.Start.DateTBA || raw.Dates.Start.TimeTBA || raw.Dates.Start.NoSpecificTime ||
		len(raw.Embedded.Venues) != 1 {
		return radar.Event{}, false
	}
	switch raw.Dates.Status.Code {
	case "onsale", "offsale": // Listing exists; tickets are not guaranteed.
	default:
		return radar.Event{}, false
	}
	v := raw.Embedded.Venues[0]
	if !strings.EqualFold(v.City.Name, city) || v.Country.CountryCode != "US" || v.Name == "" {
		return radar.Event{}, false
	}
	start, end := raw.Dates.Start.DateTime, raw.Dates.End.DateTime
	estimated := raw.Dates.End.Approximate
	if end.IsZero() {
		if duration == 0 {
			return radar.Event{}, false
		}
		end, estimated = start.Add(duration), true
	}
	if !end.After(start) || start.Before(trip.Start) || end.After(trip.End) {
		return radar.Event{}, false
	}
	if loc, err := time.LoadLocation(raw.Dates.Timezone); err == nil && raw.Dates.Timezone != "" && raw.Dates.Timezone != "Local" {
		start, end = start.In(loc), end.In(loc)
	}
	e := radar.Event{ID: "tm:" + raw.ID, Name: raw.Name, City: city, Venue: v.Name, Start: start, End: end, EndEstimated: estimated, Source: "Ticketmaster Discovery"}
	if u, err := url.Parse(raw.URL); err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil {
		u.RawQuery, u.Fragment = "", ""
		e.Source += ": " + u.String()
	}
	seen := map[string]bool{}
	for _, c := range raw.Classifications {
		for _, name := range []string{c.Genre.Name, c.SubGenre.Name} {
			name = strings.TrimSpace(name)
			k := strings.ToLower(name)
			if k != "" && k != "undefined" && k != "other" && !seen[k] {
				e.Genres = append(e.Genres, name)
				seen[k] = true
			}
		}
	}
	for _, a := range raw.Embedded.Attractions {
		if name := strings.TrimSpace(a.Name); name != "" {
			e.Artists = append(e.Artists, name)
		}
	}
	return e, true
}
