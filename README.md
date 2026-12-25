# Beatbound

A house music event radar for planning weekends and trips around shows. The idea is to find events that match your taste, then figure out which combination of cities and shows is actually feasible.

This is a work in progress. The plan is to use the [Mecatl](https://github.com/stacklok/mecatl) Go engine to connect event discovery, travel-route tools and a resumable planning session, with human approval before exporting a proposed itinerary.

The public demo will use fictional events and travel times; no personal itineraries or account credentials are included. It does not book tickets or travel.

## Development

Requires Go 1.27.3 or later.

```sh
go test ./...
```
