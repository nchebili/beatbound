# Beatbound

A house music event radar for planning weekends and trips around shows. The idea is to find events that match your taste, then figure out which combination of cities and shows is actually feasible.

It uses the [Mecatl](https://github.com/stacklok/mecatl) Go engine to connect event discovery, travel-route tools and a resumable planning session, with human approval before exporting a proposed itinerary.

The public demo uses fictional events and travel times; no personal itineraries or account credentials are included. It does not book tickets or travel.

## Development

Requires Go 1.27.3 or later.

```sh
go test ./...
```

## One-command demo

```sh
bash scripts/demo.sh
```

The script builds a temporary binary and starts separate processes to test
Mecatl tool execution, a route refresh after restarting, and export permission.
It explicitly tests both denial and approval using scripted answers **only**
for the fictional temporary itinerary. It deletes the test files at the end.
For a real local trip, use the manual commands below and approve exports yourself.

## Try the route planner

```sh
go run ./cmd/beatbound -input examples/weekend.json
```

This example uses fictional lineups and estimated transfers. The Saturday
afternoon show wins because it matches more preferences. The Friday after-hours
set and Saturday afternoon set cannot both fit: after an eight-hour rest, there
isn't time to get back to Philadelphia.

Edit the JSON to supply your own events and door-to-door transfer estimates.
Use `-json` for a machine-readable plan. Event times require RFC3339 timestamps
with offsets. Favorite artists count twice; each matching genre and venue counts
once. The solver prioritizes the total match score, then shorter buffered travel.
It conservatively reserves uninterrupted rest after every show and a buffer on
each transfer leg, including the return journey. It assumes transfers can depart
whenever needed; check actual timetables separately.

## Run through Mecatl (offline)

```sh
go run ./cmd/beatbound -input examples/weekend.json -agent
```

This executes the actual Mecatl engine with its scripted mock model provider.
You will see the `FindEvents` and `PlanRoute` tool calls and results on stderr.
The itinerary comes from the Go route tool, not the scripted assistant text.
No model API key is required; this mode demonstrates tool orchestration, not
natural-language reasoning. The agent only receives the supplied input and has
no shell, network, or booking tools. Export is a separate permission-gated tool; see below.

## Refresh a saved session

```sh
go run ./cmd/beatbound -input examples/weekend.json -session-dir data/weekend
go run ./cmd/beatbound -input examples/weekend-refreshed.json -session-dir data/weekend
```

The second invocation loads the actual Mecatl JSONL session in a new
process, reattaches the same in-memory environment identity, and reopens
the completed turn. The refreshed fictional catalog no longer includes
the Saturday afternoon show, so the route now includes the Friday overnight
set and Saturday night show. The CLI explains the route differences on
stderr, separately from the plan JSON.

Use a separate directory for each trip. Session history and tool audit logs
are plaintext, stored locally in an owner-only directory; keep them out of
Git. Only completed turns are reopened. If a process stops mid-turn, the
tool refuses to replay the incomplete session; retain the logs and start
in a new directory.

## Watch a local event catalog

```sh
mkdir -p data
cp examples/weekend.json data/events.json
go run ./cmd/beatbound -input data/events.json -session-dir data/watch -watch 10s
```

In another terminal, replace the input with the refreshed fixture:

```sh
cp examples/weekend-refreshed.json data/events.json
```

The watcher detects changed files, runs another real Mecatl turn and prints the
revised itinerary and differences. An unchanged catalog does not create more
turns. If the file is temporarily missing or invalid while being edited, the
last completed itinerary stays intact. Stop with Ctrl-C. The CLI does not
fetch live events; update the local catalog yourself from sources you trust.
Export requires a separate interactive run, never the background watcher.

## Export a proposed itinerary

```sh
go run ./cmd/beatbound -input examples/weekend-refreshed.json -session-dir data/weekend -export weekend.ics
```

The actual Mecatl permission policy pauses before `ExportItinerary` runs.
The CLI prints the selected events and the exact local destination, and
accepts only an explicit yes. Declining or closing input creates no file.
An approved export writes a new owner-only iCalendar file with UTC event
times, escaped text, and stable event IDs. An existing file is never
overwritten. Travel legs are estimates and are intentionally not exported
as confirmed scheduled connections. Nothing is written to a live calendar.

## Optional: discover events with Ticketmaster

The separate discovery command can refresh a catalog using your own
[Ticketmaster Discovery API key](https://developer.ticketmaster.com/products-and-docs/apis/discovery-manual/v2/).
It queries official event metadata, not ticket availability or venue schedules.
The normal offline demo has no dependency on this API.

Create your own trip JSON with an empty `events` array, date window, preference
tags, and estimated door-to-door transfers. See the example input for the schema.
Keep it in the ignored `data/` directory. With `TICKETMASTER_API_KEY` already
set in your local shell:

```sh
go run ./cmd/beatbound-discover -input data/trip.json \
  -cities 'Philadelphia,New York' -keyword house -estimate-duration 6h \
  > data/events.next.json && mv data/events.next.json data/events.json
```

Feed `data/events.json` to the local watcher. Run the discovery command again
using the current catalog as input for another refresh. A successful response
replaces all previous Ticketmaster rows while preserving manually entered
events and route settings; errors produce no plan data, so the existing
catalog stays in place. Use the same city set and query for repeated checks.

The importer covers US cities only and keeps the API's genre and attraction
names. A keyword match is not a genre label. For broad results, consider adding
`Dance/Electronic` to your genre preferences alongside your favorite subgenres.
Many club listings do not publish end times. Without
`-estimate-duration` the importer skips them; with it, estimated ends are
explicitly labeled in both plans and exports. Always confirm times and tickets
with the venue. Listings with unknown start times, unsupported statuses, or
ambiguous venues are skipped. This adapter is tested against mocked official
response shapes; live use requires your own key and has not been tested here.
