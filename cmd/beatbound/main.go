package main

import (
	"bufio"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/nchebili/beatbound/internal/harness"
	"github.com/nchebili/beatbound/internal/radar"
)

func readInputBytes(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	const maxBytes = 4 << 20
	data, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxBytes {
		return nil, fmt.Errorf("input exceeds 4 MiB")
	}
	return data, nil
}

func parseInput(data []byte) (radar.Input, error) {
	var input radar.Input
	if err := json.Unmarshal(data, &input); err != nil {
		return input, fmt.Errorf("read trip JSON: %w", err)
	}
	return input, input.Validate()
}

func run(args []string, out, errOut io.Writer) error {
	return runWithInput(args, strings.NewReader(""), out, errOut)
}

func runWithInput(args []string, in io.Reader, out, errOut io.Writer) error {
	return runContext(context.Background(), args, in, out, errOut)
}

func runContext(ctx context.Context, args []string, in io.Reader, out, errOut io.Writer) error {
	flags := flag.NewFlagSet("beatbound", flag.ContinueOnError)
	flags.SetOutput(errOut)
	inputPath := flags.String("input", "", "trip, events and transfer durations as JSON")
	agentMode := flags.Bool("agent", false, "run the real Mecatl engine with scripted offline model turns")
	sessionDir := flags.String("session-dir", "", "persist and resume an offline agent session in this private local directory")
	exportPath := flags.String("export", "", "request approval to export the selected itinerary to a new local .ics file")
	jsonOut := flags.Bool("json", false, "print the selected plan as JSON")
	watch := flags.Duration("watch", 0, "refresh when the local input changes (e.g. 30s; requires -session-dir)")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *inputPath == "" || flags.NArg() > 0 {
		flags.Usage()
		return fmt.Errorf("provide -input")
	}
	if *watch != 0 {
		if *watch < time.Second || *sessionDir == "" || *exportPath != "" || *jsonOut {
			return fmt.Errorf("-watch requires an interval of at least 1s, -session-dir, and no -export or -json")
		}
		fmt.Fprintln(errOut, "Watching local input for changes; press Ctrl-C to stop.")
		return watchInput(ctx, *inputPath, *watch, errOut, func(input radar.Input) error {
			return planAndPrint(ctx, input, true, *sessionDir, "", false, in, out, errOut)
		})
	}
	data, err := readInputBytes(*inputPath)
	if err != nil {
		return err
	}
	input, err := parseInput(data)
	if err != nil {
		return err
	}
	return planAndPrint(ctx, input, *agentMode, *sessionDir, *exportPath, *jsonOut, in, out, errOut)
}

func planAndPrint(ctx context.Context, input radar.Input, agentMode bool, sessionDir, exportPath string, jsonOut bool, in io.Reader, out, errOut io.Writer) error {
	var plan radar.Plan
	var err error
	if agentMode || sessionDir != "" || exportPath != "" {
		var export *harness.ExportOptions
		if exportPath != "" {
			export = &harness.ExportOptions{Path: exportPath, Approve: func(plan radar.Plan, path string) bool {
				fmt.Fprintln(errOut, "Mecatl requests permission: export itinerary to", path)
				for _, stop := range plan.Stops {
					note := ""
					if stop.Event.EndEstimated {
						note = " [estimated end]"
					}
					fmt.Fprintf(errOut, "  %s – %s — %s (%s)%s\n", stop.Event.Start.Format(time.RFC3339), stop.Event.End.Format(time.RFC3339), stop.Event.Name, stop.Event.City, note)
				}
				fmt.Fprint(errOut, "Write this new local calendar file? [y/N] ")
				answer, _ := bufio.NewReader(in).ReadString('\n')
				return strings.EqualFold(strings.TrimSpace(answer), "y") || strings.EqualFold(strings.TrimSpace(answer), "yes")
			}}
		}

		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		var report harness.Report
		var err error
		if sessionDir != "" {
			report, err = harness.PersistentWithExport(ctx, input, sessionDir, export)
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
			fmt.Fprintln(errOut, "Exported itinerary to", exportPath)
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
	if jsonOut {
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
		if e.EndEstimated {
			fmt.Fprintln(out, "    Estimated end time; verify before traveling.")
		}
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
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := runContext(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr); err != nil {
		if err == flag.ErrHelp {
			return
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
