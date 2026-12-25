package harness

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/nchebili/beatbound/internal/radar"
	"github.com/stacklok/mecatl/engine/adapter/memfs"
	"github.com/stacklok/mecatl/engine/adapter/memledger"
	"github.com/stacklok/mecatl/engine/adapter/memstore"
	"github.com/stacklok/mecatl/engine/adapter/mockllm"
	"github.com/stacklok/mecatl/engine/adapter/permpolicy"
	"github.com/stacklok/mecatl/engine/agent"
	"github.com/stacklok/mecatl/engine/governance"
	"github.com/stacklok/mecatl/engine/session"
	"github.com/stacklok/mecatl/engine/tool"
)

type Report struct {
	Plan  radar.Plan
	Trace []string
}

// Offline runs the real Mecatl engine with scripted model turns, making
// tool execution reproducible without credentials. The returned plan is the
// actual result emitted by the optimizer tool, not generated model text.
func Offline(ctx context.Context, input radar.Input) (Report, error) {
	var report Report
	if err := input.Validate(); err != nil {
		return report, err
	}
	provider := mockllm.New(
		mockllm.ToolCallTurn(session.NewToolCall("find-1", findTool, json.RawMessage(`{"limit":25}`))),
		mockllm.ToolCallTurn(session.NewToolCall("plan-1", planTool, json.RawMessage(`{}`))),
		mockllm.TextTurn("Route calculation complete."),
	)
	policy := permpolicy.NewPolicy([]governance.Rule{
		{Tool: findTool, Effect: governance.Allow},
		{Tool: planTool, Effect: governance.Allow},
	}, nil)
	engine := agent.NewEngine(agent.Deps{
		LLM: provider, Catalog: catalog(input), Policy: policy,
		Model: "scripted-offline", Store: memstore.New(),
	})
	ref := session.EnvironmentRef{Kind: session.EnvKindMem, ID: "/beatbound", Revision: "v1"}
	sess := session.New("beatbound-demo", session.ModeDefault, ref, session.Limits{}, time.Now())
	env := tool.MustEnvironment(ref, memfs.NewWorkspace("/beatbound"), memledger.New(), nil)
	run := engine.Run(ctx, sess, env, agent.RunRequest{Text: "Find matching events and calculate an itinerary."})
	foundPlan := false
	var resultErr error
	var terminal *session.ResultPayload
	for ev := range run.Events() {
		switch ev.Type {
		case session.EvToolCall:
			if ev.ToolCall != nil {
				report.Trace = append(report.Trace, "call "+ev.ToolCall.Name)
			}
		case session.EvPermissionAsk:
			// No approval should be needed for the two read-only tools.
			// Refuse any unexpected permission request rather than hang.
			if ev.Ask != nil {
				run.Approve(ev.Ask.AskID, session.VerdictDeny)
			}
			resultErr = fmt.Errorf("unexpected permission request")
		case session.EvToolResult:
			if r := ev.ToolResult; r != nil {
				report.Trace = append(report.Trace, fmt.Sprintf("result %s (error=%t)", r.CallID, r.IsError))
				if r.IsError {
					resultErr = fmt.Errorf("tool %s: %s", r.CallID, r.Content)
				} else if r.CallID == "plan-1" {
					if err := json.Unmarshal([]byte(r.Content), &report.Plan); err != nil {
						resultErr = err
					} else {
						foundPlan = true
					}
				}
			}
		case session.EvResult:
			terminal = ev.Result
		}
	}
	if resultErr != nil {
		return report, resultErr
	}
	if terminal == nil || terminal.Stop != session.StopEndTurn {
		return report, fmt.Errorf("Mecatl run did not finish successfully: %+v", terminal)
	}
	if !foundPlan {
		return report, fmt.Errorf("Mecatl did not return a route")
	}
	return report, nil
}
