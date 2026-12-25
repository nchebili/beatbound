# Beatbound

A house music event radar for planning weekends and trips around shows. The idea is to find events that match your taste, then figure out which combination of cities and shows is actually feasible.

This is a work in progress. It uses the [Mecatl](https://github.com/stacklok/mecatl) Go engine to connect event discovery, travel-route tools and a resumable planning session, with human approval before exporting a proposed itinerary.

The public demo will use fictional events and travel times; no personal itineraries or account credentials are included. It does not book tickets or travel.

## Development

Requires Go 1.27.3 or later.

```sh
go test ./...
```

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
no shell, network, or booking tools. Export approval is still in progress.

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
in a new directory. No background monitoring yet.
