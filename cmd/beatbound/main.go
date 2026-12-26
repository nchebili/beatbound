package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/nchebili/beatbound/internal/harness"
	"github.com/nchebili/beatbound/internal/radar"
)

func readInput(path string) (radar.Input, error) {
	var input radar.Input
	f, err := os.Open(path)
	if err != nil {
		return input, err
	}
	defer f.Close()

	const maxBytes = 4 << 20
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return input, err
	}
	if len(data) > maxBytes {
		return input, fmt.Errorf("input exceeds 4 MiB")
	}
	if err := json.Unmarshal(data, &input); err != nil {
		return input, fmt.Errorf("read trip JSON: %w", err)
	}
	return input, input.Validate()
}

func run(args []string, out, errOut io.Writer) error {
	return runWithInput(args, strings.NewReader(""), out, errOut)
}

func runWithInput(args []string, in io.Reader, out, errOut io.Writer) error {
	flags := flag.NewFlagSet("beatbound", flag.ContinueOnError)
	flags.SetOutput(errOut)
	inputPath := flags.String("input", "", "trip, events and transfer durations as JSON")
	agentMode := flags.Bool("agent", false, "run the real Mecatl engine with scripted offline model turns")
	sessionDir := flags.String("session-dir", "", "persist and resume an offline agent session in this private local directory")
	exportPath := flags.String("export", "", "request approval to export the selected itinerary to a new local .ics file")
	jsonOut := flags.Bool("json", false, "print the selected plan as JSON")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *inputPath == "" || flags.NArg() > 0 {
		flags.Usage()
		return fmt.Errorf("provide -input")
	}
	input, err := readInput(*inputPath)
	if err != nil {
		return err
	}
	var plan radar.Plan
	if *agentMode || *sessionDir != "" || *exportPath != "" {
		var export *harness.ExportOptions
		if *exportPath != "" {
			export = &harness.ExportOptions{Path: *exportPath, Approve: func(plan radar.Plan, path string) bool {
				fmt.Fprintln(errOut, "Mecatl requests permission: export itinerary to", path)
				for _, stop := range plan.Stops {
					fmt.Fprintf(errOut, "  %s — %s (%s)\n", stop.Event.Start.Format(time.RFC3339), stop.Event.Name, stop.Event.City)
				}
				fmt.Fprint(errOut, "Write this new local calendar file? [y/N] ")
				answer, _ := bufio.NewReader(in).ReadString('\n')
				return strings.EqualFold(strings.TrimSpace(answer), "y") || strings.EqualFold(strings.TrimSpace(answer), "yes")
			}}
		}

		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		var report harness.Report
		var err error
		if *sessionDir != "" {
			report, err = harness.PersistentWithExport(ctx, input, *sessionDir, export)
		} else {
			report, err = harness.OfflineWithExport(ctx, input, export)
		}
		for _, line := range report.Trace {
			fmt.Fprintln(errOut, "Mecatl:", line)
		}
		if err != nil {
			return err
		}
		if report.Exported {
			fmt.Fprintln(errOut, "Exported itinerary to", *exportPath)
		}
		if report.ExportDenied {
			fmt.Fprintln(errOut, "Export declined; nothing was written.")
		}
		plan = report.Plan
		if report.Previous != nil {
			fmt.Fprintln(errOut, "Resumed saved session:")
			for _, change := range radar.DescribeChanges(*report.Previous, plan, input.Events) {
				fmt.Fprintln(errOut, " ", change)
			}
		}
	} else {
		plan, err = radar.Optimize(input)
		if err != nil {
			return err
		}
	}
	if *jsonOut {
		enc := json.NewEncoder(out)
		enc.SetIndent("", "  ")
		return enc.Encode(plan)
	}
	fmt.Fprintf(out, "%s → %s | %d matched points · %d shows · %d min travel\n", input.Trip.Origin, input.Trip.Destination, plan.Score, len(plan.Stops), plan.TravelMinutes)
	fmt.Fprintf(out, "Rest: %d min after each show | Transfer buffer: %d min per leg\n", input.Trip.RestMinutes, input.Trip.Buffer)
	fmt.Fprintln(out, "Travel durations are estimates from the supplied input, not verified schedules.")
	for _, stop := range plan.Stops {
		printJourney(out, stop.Inbound)
		e := stop.Event
		fmt.Fprintf(out, "  %s – %s | %s @ %s, %s (+%d)\n",
			e.Start.Format("Jan 2 15:04 -07:00"), e.End.Format("Jan 2 15:04 -07:00"),
			e.Name, e.Venue, e.City, stop.Score)
		if e.Source != "" {
			fmt.Fprintf(out, "    Source: %s\n", e.Source)
		}
	}
	printJourney(out, plan.Return)
	if len(plan.Stops) == 0 {
		fmt.Fprintln(out, "No matching shows fit the trip constraints.")
	}
	return nil
}

func printJourney(out io.Writer, journey radar.Journey) {
	for _, leg := range journey.Legs {
		fmt.Fprintf(out, "  Transfer: %s → %s (%s, %d min)\n", leg.From, leg.To, leg.Mode, leg.Minutes)
	}
}

func main() {
	if err := runWithInput(os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		if err == flag.ErrHelp {
			return
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
