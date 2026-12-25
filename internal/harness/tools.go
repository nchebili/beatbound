package harness

import (
	"context"
	"encoding/json"
	"sort"

	"github.com/nchebili/beatbound/internal/radar"
	"github.com/stacklok/mecatl/engine/session"
	"github.com/stacklok/mecatl/engine/tool"
)

const (
	findTool = "FindEvents"
	planTool = "PlanRoute"
)

type catalogTool struct {
	spec tool.ToolSpec
	run  func(session.ToolCall) session.ToolResult
}

func (t catalogTool) Spec() tool.ToolSpec { return t.spec }
func (t catalogTool) ReadOnly() bool      { return true }
func (t catalogTool) Execute(ctx context.Context, call session.ToolCall, _ tool.Environment) (session.ToolResult, error) {
	if err := ctx.Err(); err != nil {
		return session.ToolResult{}, err
	}
	return t.run(call), nil
}

func jsonResult(id session.ToolCallID, v any) session.ToolResult {
	data, err := json.Marshal(v)
	if err != nil {
		return session.NewToolError(id, err.Error())
	}
	return session.NewToolResult(id, string(data))
}

type match struct {
	Event radar.Event `json:"event"`
	Score int         `json:"score"`
}

// Tools expose only the loaded trip snapshot. There is no arbitrary path,
// shell, network access or booking capability in this catalog.
func catalog(input radar.Input) *tool.Catalog {
	c := tool.NewCatalog()
	c.MustRegister(catalogTool{spec: tool.ToolSpec{
		Name: findTool, Description: "Find matching events in the current trip window, ranked by preferences. All results use the supplied event source; check the source label.",
		Schema: json.RawMessage(`{"type":"object","properties":{"limit":{"type":"integer","minimum":1,"maximum":50}},"required":[],"additionalProperties":false}`),
	}, run: func(call session.ToolCall) session.ToolResult {
		args := struct {
			Limit int `json:"limit"`
		}{Limit: 25}
		if msg, ok := session.ParseArgs(call, &args); !ok {
			return session.NewToolError(call.ID, msg)
		}
		if args.Limit < 1 || args.Limit > 50 {
			return session.NewToolError(call.ID, "limit must be 1–50")
		}
		matches := []match{}
		for _, e := range input.Events {
			score := radar.ShowScore(e, input.Trip)
			if score > 0 && !e.Start.Before(input.Trip.Start) && !e.End.After(input.Trip.End) {
				matches = append(matches, match{e, score})
			}
		}
		sort.Slice(matches, func(i, j int) bool {
			if matches[i].Score != matches[j].Score {
				return matches[i].Score > matches[j].Score
			}
			if !matches[i].Event.Start.Equal(matches[j].Event.Start) {
				return matches[i].Event.Start.Before(matches[j].Event.Start)
			}
			return matches[i].Event.ID < matches[j].Event.ID
		})
		if len(matches) > args.Limit {
			matches = matches[:args.Limit]
		}
		return jsonResult(call.ID, matches)
	}})
	c.MustRegister(catalogTool{spec: tool.ToolSpec{
		Name: planTool, Description: "Compute the best feasible route for all matching events in the loaded trip. Applies travel estimates, buffers, rest, and required destination; not a booking or verified timetable.",
		Schema: json.RawMessage(`{"type":"object","properties":{},"additionalProperties":false}`),
	}, run: func(call session.ToolCall) session.ToolResult {
		// Explicitly reject any attempt to override the configured trip.
		var args map[string]json.RawMessage
		if msg, ok := session.ParseArgs(call, &args); !ok {
			return session.NewToolError(call.ID, msg)
		}
		if len(args) != 0 {
			return session.NewToolError(call.ID, "PlanRoute accepts no arguments")
		}
		plan, err := radar.Optimize(input)
		if err != nil {
			return session.NewToolError(call.ID, err.Error())
		}
		return jsonResult(call.ID, plan)
	}})
	return c
}
