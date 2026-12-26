package discovery

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/nchebili/beatbound/internal/radar"
)

type transport func(*http.Request) (*http.Response, error)

func (f transport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func trip() radar.Trip {
	return radar.Trip{Start: time.Date(2027, 2, 5, 18, 0, 0, 0, time.UTC), End: time.Date(2027, 2, 8, 18, 0, 0, 0, time.UTC)}
}

func event(id, start, end, status string) string {
	return fmt.Sprintf(`{"id":%q,"name":"Fictional lineup","url":"https://www.ticketmaster.com/example?apikey=example-secret","dates":{"start":{"dateTime":%q},"end":%s,"timezone":"America/New_York","status":{"code":%q}},"classifications":[{"genre":{"name":"Dance/Electronic"},"subGenre":{"name":"House"}}],"_embedded":{"venues":[{"name":"Demo Room","city":{"name":"New York"},"country":{"countryCode":"US"}}],"attractions":[{"name":"Demo Artist"}]}}`, id, start, end, status)
}
func response(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}
}

func TestFetchCompleteSnapshot(t *testing.T) {
	realEnd := `{"dateTime":"2027-02-06T11:00:00Z"}`
	one := event("overnight", "2027-02-06T04:00:00Z", realEnd, "onsale")
	two := event("unknown-end", "2027-02-07T04:00:00Z", "{}", "offsale")
	canceled := event("cancelled", "2027-02-07T04:00:00Z", `{"dateTime":"2027-02-07T09:00:00Z"}`, "cancelled")
	calls := 0
	client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		calls++
		q := r.URL.Query()
		if r.URL.Scheme != "https" || r.URL.Host != "app.ticketmaster.com" || r.URL.Path != "/discovery/v2/events.json" ||
			q.Get("apikey") != "example-secret" || q.Get("city") != "New York" || q.Get("countryCode") != "US" ||
			q.Get("keyword") != "house" || q.Get("startDateTime") != "2027-02-05T18:00:00Z" || q.Get("endDateTime") != "2027-02-08T18:00:00Z" {
			t.Error("request did not use documented filters")
		}
		if q.Get("page") == "0" {
			return response(200, `{"page":{"number":0,"totalPages":2,"totalElements":4},"_embedded":{"events":[`+one+`,`+canceled+`]}}`), nil
		}
		if q.Get("page") == "1" {
			return response(200, `{"page":{"number":1,"totalPages":2,"totalElements":4},"_embedded":{"events":[`+one+`,`+two+`]}}`), nil
		}
		return nil, errors.New("unexpected page")
	})}
	result, err := Fetch(context.Background(), client, "example-secret", trip(), Options{Cities: []string{"New York", "new york"}, Keyword: "house", EstimatedEnd: 6 * time.Hour})
	if err != nil || len(result.Events) != 2 || result.Skipped != 1 || calls != 2 {
		t.Fatalf("invalid result: %+v, %v, %d", result, err, calls)
	}
	first, last := result.Events[0], result.Events[1]
	if first.ID != "tm:overnight" || first.EndEstimated || first.Start.Hour() != 23 || first.End.Hour() != 6 || first.Genres[1] != "House" || first.Artists[0] != "Demo Artist" || strings.Contains(first.Source, "example-secret") {
		t.Fatalf("incorrect conversion: %+v", first)
	}
	if last.ID != "tm:unknown-end" || !last.EndEstimated || last.End.Sub(last.Start) != 6*time.Hour {
		t.Fatalf("incorrect estimated end: %+v", last)
	}
	calls = 0
	result, err = Fetch(context.Background(), client, "example-secret", trip(), Options{Cities: []string{"New York"}, Keyword: "house"})
	if err != nil || len(result.Events) != 1 || result.Skipped != 2 {
		t.Fatalf("missing end should be skipped: %+v, %v", result, err)
	}
}

func TestFetchFailuresNeverReturnPartialOrLeakKey(t *testing.T) {
	one := event("overnight", "2027-02-06T04:00:00Z", `{"dateTime":"2027-02-06T11:00:00Z"}`, "onsale")
	for _, mode := range []string{"network", "429", "redirect", "overflow", "bad json"} {
		t.Run(mode, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.Host != "app.ticketmaster.com" {
					t.Fatal("redirect followed")
				}
				if calls == 1 {
					return response(200, `{"page":{"number":0,"totalPages":2,"totalElements":2},"_embedded":{"events":[`+one+`]}}`), nil
				}
				switch mode {
				case "network":
					return nil, errors.New("example-secret")
				case "429":
					return response(429, "example-secret"), nil
				case "redirect":
					resp := response(302, "")
					resp.Header.Set("Location", "https://example.org")
					return resp, nil
				case "overflow":
					return response(200, `{"page":{"number":1,"totalPages":6,"totalElements":600}}`), nil
				default:
					return response(200, "example-secret"), nil
				}
			})}
			result, err := Fetch(context.Background(), client, "example-secret", trip(), Options{Cities: []string{"New York"}})
			if err == nil || len(result.Events) != 0 || strings.Contains(err.Error(), "example-secret") || calls != 2 {
				t.Fatalf("unsafe refresh failure: %v %+v; calls=%d", err, result, calls)
			}
		})
	}
}

func TestMissingKeyDoesNotContactService(t *testing.T) {
	client := &http.Client{Transport: transport(func(*http.Request) (*http.Response, error) { t.Fatal("no key should mean no request"); return nil, nil })}
	_, err := Fetch(context.Background(), client, "", trip(), Options{Cities: []string{"New York"}})
	if err == nil {
		t.Fatal("expected credential error")
	}
}
