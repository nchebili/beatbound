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
	"github.com/stacklok/mecatl/engine/port"
	"github.com/stacklok/mecatl/engine/session"
	"github.com/stacklok/mecatl/engine/tool"
)

type Report struct {
	Plan         radar.Plan
	Trace        []string
	Previous     *radar.Plan
	Exported     bool
	ExportDenied bool
}

// Offline runs the real Mecatl engine with scripted model turns, making
// tool execution reproducible without credentials. The returned plan is the
// actual result emitted by the optimizer tool, not generated model text.
func Offline(ctx context.Context, input radar.Input) (Report, error) {
	return OfflineWithExport(ctx, input, nil)
}

func OfflineWithExport(ctx context.Context, input radar.Input, export *ExportOptions) (Report, error) {
	ref := session.EnvironmentRef{Kind: session.EnvKindMem, ID: "/beatbound", Revision: "v1"}
	return offline(ctx, input, memstore.New(), nil, session.New("beatbound-demo", session.ModeDefault, ref, session.Limits{}, time.Now()), export)
}

func offline(ctx context.Context, input radar.Input, store port.SessionStore, recorder port.ToolCallRecorder, sess *session.Session, export *ExportOptions) (Report, error) {
	var report Report
	if err := input.Validate(); err != nil {
		return report, err
	}
	runID := fmt.Sprint(len(sess.Conversation.Messages) + 1)
	findID := session.ToolCallID("find-" + runID)
	planID := session.ToolCallID("plan-" + runID)
	report.Previous = lastPlan(sess)
	turns := []mockllm.Turn{
		mockllm.ToolCallTurn(session.NewToolCall(findID, findTool, json.RawMessage(`{"limit":25}`))),
		mockllm.ToolCallTurn(session.NewToolCall(planID, planTool, json.RawMessage(`{}`))),
	}
	rules := []governance.Rule{
		{Tool: findTool, Effect: governance.Allow},
		{Tool: planTool, Effect: governance.Allow},
	}
	cat := catalog(input)
	exportID := session.ToolCallID("export-" + runID)
	if export != nil {
		if export.Path == "" || export.Approve == nil {
			return report, fmt.Errorf("export requires an output path and approval callback")
		}
		cat.MustRegister(itineraryTool{input: input, path: export.Path})
		rules = append(rules, governance.Rule{Tool: exportTool, Effect: governance.Ask})
		turns = append(turns, mockllm.ToolCallTurn(session.NewToolCall(exportID, exportTool, json.RawMessage(`{}`))))
	}
	turns = append(turns, mockllm.TextTurn("Route calculation complete."))
	provider := mockllm.New(turns...)
	policy := permpolicy.NewPolicy(rules, nil)
	engine := agent.NewEngine(agent.Deps{
		LLM: provider, Catalog: cat, Policy: policy,
		Model: "scripted-offline", Store: store, ToolCallRecorder: recorder,
	})
	ref := sess.EnvironmentRef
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
			if ev.Ask == nil {
				resultErr = fmt.Errorf("missing permission ask")
				continue
			}
			verdict := session.VerdictDeny
			if export != nil && ev.Ask.Tool == exportTool && ev.Ask.Call == exportID && foundPlan && resultErr == nil {
				report.Trace = append(report.Trace, "approval requested for "+exportTool)
				if export.Approve(report.Plan, export.Path) {
					verdict = session.VerdictAllowOnce
				} else {
					report.ExportDenied = true
				}
			} else {
				resultErr = fmt.Errorf("unexpected permission request")
			}
			if err := run.Approve(ev.Ask.AskID, verdict); err != nil {
				resultErr = err
			}
		case session.EvToolResult:
			if r := ev.ToolResult; r != nil {
				report.Trace = append(report.Trace, fmt.Sprintf("result %s (error=%t)", r.CallID, r.IsError))
				if r.CallID == exportID && report.ExportDenied && r.IsError {
					report.Trace = append(report.Trace, "export denied; no file written")
				} else if r.IsError {
					resultErr = fmt.Errorf("tool %s: %s", r.CallID, r.Content)
				} else if r.CallID == exportID {
					report.Exported = true
				} else if r.CallID == planID {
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
	if export != nil && !report.Exported && !report.ExportDenied {
		return report, fmt.Errorf("export did not complete")
	}
	if !foundPlan {
		return report, fmt.Errorf("Mecatl did not return a route")
	}
	// Explicitly verify the completed snapshot was persisted before reporting success.
	if err := store.Save(ctx, sess); err != nil {
		return report, fmt.Errorf("save completed session: %w", err)
	}
	return report, nil
}
