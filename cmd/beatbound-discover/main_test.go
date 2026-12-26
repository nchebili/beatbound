package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nchebili/beatbound/internal/discovery"
	"github.com/nchebili/beatbound/internal/radar"
)

func TestRefreshPreservesManualEventsAndProducesNoPartialOutput(t *testing.T) {
	data, err := os.ReadFile("../../examples/weekend.json")
	if err != nil {
		t.Fatal(err)
	}
	var input radar.Input
	if err := json.Unmarshal(data, &input); err != nil {
		t.Fatal(err)
	}
	old := input.Events[0]
	old.ID = "tm:previous"
	input.Events = append(input.Events, old)
	path := filepath.Join(t.TempDir(), "trip.json")
	data, err = json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	fresh := old
	fresh.ID = "tm:fresh"
	fresh.EndEstimated = true
	failed := false
	fetch := func(_ context.Context, _ *http.Client, key string, trip radar.Trip, opts discovery.Options) (discovery.Result, error) {
		if key != "fake" || !trip.Start.Equal(input.Trip.Start) || len(opts.Cities) != 2 || opts.Keyword != "house" || opts.EstimatedEnd != 6*time.Hour {
			t.Fatal("incorrect configured query")
		}
		if failed {
			return discovery.Result{}, errors.New("fixture provider failure")
		}
		return discovery.Result{Events: []radar.Event{fresh}, Skipped: 3}, nil
	}
	args := []string{"-input", path, "-cities", "New York,Philadelphia", "-keyword", "house", "-estimate-duration", "6h"}
	var out, stderr bytes.Buffer
	if err := runWithFetcher(context.Background(), args, "fake", &out, &stderr, fetch); err != nil {
		t.Fatal(err)
	}
	var catalog radar.Input
	if err := json.Unmarshal(out.Bytes(), &catalog); err != nil {
		t.Fatal(err)
	}
	if len(catalog.Events) != len(input.Events) || catalog.Events[len(catalog.Events)-1].ID != "tm:fresh" || !catalog.Events[len(catalog.Events)-1].EndEstimated || strings.Contains(out.String(), "tm:previous") ||
		!strings.Contains(stderr.String(), "skipped 3") || len(catalog.Transfers) != len(input.Transfers) {
		t.Fatalf("refresh lost data or kept stale source: %+v", catalog)
	}
	out.Reset()
	failed = true
	if err := runWithFetcher(context.Background(), args, "fake", &out, &stderr, fetch); err == nil || out.Len() != 0 {
		t.Fatal("failed refresh wrote partial output")
	}
}
