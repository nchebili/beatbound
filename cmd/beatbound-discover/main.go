// beatbound-discover refreshes the local catalog using an explicitly configured
// Ticketmaster API key. It prints JSON; it never overwrites a catalog itself.
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/nchebili/beatbound/internal/discovery"
	"github.com/nchebili/beatbound/internal/radar"
)

type fetchEvents func(context.Context, *http.Client, string, radar.Trip, discovery.Options) (discovery.Result, error)

func run(ctx context.Context, args []string, key string, stdout, stderr io.Writer) error {
	return runWithFetcher(ctx, args, key, stdout, stderr, discovery.Fetch)
}

func runWithFetcher(ctx context.Context, args []string, key string, stdout, stderr io.Writer, fetch fetchEvents) error {
	f := flag.NewFlagSet("beatbound-discover", flag.ContinueOnError)
	f.SetOutput(stderr)
	input := f.String("input", "", "existing local JSON containing trip preferences and transfer estimates")
	cities := f.String("cities", "", "comma-separated US city names matching the transfer catalog")
	keyword := f.String("keyword", "", "optional Discovery keyword, e.g. house")
	duration := f.Duration("estimate-duration", 0, "explicit fallback event duration; otherwise skip events without an end time")
	if err := f.Parse(args); err != nil {
		return err
	}
	if *input == "" || *cities == "" || f.NArg() != 0 {
		return fmt.Errorf("provide -input and -cities")
	}
	file, err := os.Open(*input)
	if err != nil {
		return err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, 4<<20+1))
	if err != nil || len(data) > 4<<20 {
		return fmt.Errorf("cannot read input catalog (4 MiB max)")
	}
	var catalog radar.Input
	if err := json.Unmarshal(data, &catalog); err != nil {
		return fmt.Errorf("invalid input JSON")
	}
	if err := catalog.Validate(); err != nil {
		return err
	}
	result, err := fetch(ctx, nil, key, catalog.Trip, discovery.Options{
		Cities: strings.Split(*cities, ","), Keyword: *keyword, EstimatedEnd: *duration,
	})
	if err != nil {
		return err
	}
	// Refresh only Ticketmaster-derived rows; preserve user-supplied events.
	events := []radar.Event{}
	for _, e := range catalog.Events {
		if !strings.HasPrefix(e.ID, "tm:") {
			events = append(events, e)
		}
	}
	catalog.Events = append(events, result.Events...)
	if err := catalog.Validate(); err != nil {
		return err
	}
	fmt.Fprintf(stderr, "Imported %d listings; skipped %d unusable listings. Verify event times, ticket availability and transfers.\n", len(result.Events), result.Skipped)
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(catalog)
}
func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if err := run(ctx, os.Args[1:], os.Getenv("TICKETMASTER_API_KEY"), os.Stdout, os.Stderr); err != nil && err != flag.ErrHelp {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
