package application

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
)

func TestSupervisorSchedulingContextKeepsChecksAndReadback(t *testing.T) {
	const size = 60000
	payload := `{"action":"create","path":"demo.html","content":"` + strings.Repeat("x", size) + `"}`
	call := boundaryBudgetCall(t, "write-once", "workspace_change", map[string]any{
		"version": "agent-code-tools.v1", "status": "applied", "edit_id": "edit-test", "operation": "create",
		"file_written": true, "replayed": false, "review_required": false, "path": "demo.html",
		"proposed_sha256": strings.Repeat("b", 64), "diagnostics": map[string]int{"warnings": 2}, "diff": "created",
	})
	call.PayloadJSON = payload
	receipt, err := supervisorToolContextResult(call)
	if err != nil {
		t.Fatal(err)
	}
	assistant := llm.Message{Role: "assistant", ToolCalls: []llm.ToolCall{{Name: call.ToolName, ID: call.CallID, Arguments: json.RawMessage(payload)}}}
	result := llm.Message{Role: "user", ToolResults: []llm.ToolResult{{ToolCallID: call.CallID, Content: receipt}}}
	control := boundaryBudgetCall(t, "inspect", "browser_snapshot", map[string]any{"layout": "current"})
	rounds := []domain.SupervisorToolRound{{Calls: []domain.SupervisorToolCall{call}}, {Calls: []domain.SupervisorToolCall{control}}}
	req := llm.ChatRequest{Messages: []llm.Message{
		{Role: "user", Content: "original input"}, assistant, result,
		{Role: "assistant", ToolCalls: []llm.ToolCall{{Name: control.ToolName, ID: control.CallID, Arguments: json.RawMessage(`{}`)}}},
		{Role: "user", ToolResults: []llm.ToolResult{{ToolCallID: control.CallID, Content: control.ResultJSON}}},
	}, Tools: []llm.ToolSpec{{Name: "history_read"}}}
	full := supervisorSegmentBoundaryState{Reached: true, MaxRoundsReached: true}
	got := supervisorSchedulingContext(req, full, rounds, "session")
	if len(got.Messages) != 4 || !reflect.DeepEqual(got.Messages[0], req.Messages[0]) ||
		!reflect.DeepEqual(got.Messages[2:], req.Messages[3:]) || !reflect.DeepEqual(got.Tools, req.Tools) ||
		estimateModelRequestTokens(got) >= estimateModelRequestTokens(req) {
		t.Fatal("expected only the old write pair to shrink")
	}
	for _, want := range []string{session.ContentSHA256(payload), session.ContentSHA256(call.ResultJSON),
		domain.SupervisorToolResultReference(call).SourceID, "warnings", "demo.html", "recorded_applied", "omitted_arguments"} {
		if !strings.Contains(got.Messages[1].Content, want) {
			t.Fatalf("missing %q", want)
		}
	}
	if strings.Contains(got.Messages[1].Content, strings.Repeat("x", 100)) || !reflect.DeepEqual(req.Messages[1], assistant) ||
		string(req.Messages[1].ToolCalls[0].Arguments) != payload || !reflect.DeepEqual(req.Messages[2], result) {
		t.Fatal("changed the live request or left the large body in the decision")
	}
	decision := supervisorToolBoundaryRequest(got, full)
	if len(decision.Tools) != 0 || !strings.Contains(decision.Messages[len(decision.Messages)-1].Content, "continue") {
		t.Fatal("changed scheduling authority")
	}
	t.Logf("estimated model tokens %d -> %d", estimateModelRequestTokens(req), estimateModelRequestTokens(got))
	for _, stop := range []supervisorSegmentBoundaryState{{}, {MaxRoundsReached: true, ToolBudgetZero: true}, {MaxRoundsReached: true, NoAcceptedBatch: true}, {MaxRoundsReached: true, ContextPressure: true}} {
		if !reflect.DeepEqual(req, supervisorSchedulingContext(req, stop, rounds, "session")) {
			t.Fatal("compacted outside a normal boundary")
		}
	}
	for _, tc := range []string{"no recall", "failed", "proposal", "mixed", "replay", "text", "unexpected result", "image", "last round", "tiny"} {
		t.Run(tc, func(t *testing.T) {
			alt := req
			alt.Messages = append([]llm.Message{}, req.Messages...)
			batch := append([]domain.SupervisorToolRound{}, rounds...)
			old := call
			switch tc {
			case "no recall":
				alt.Tools = nil
			case "failed":
				old.Status = domain.SupervisorToolFailed
			case "proposal":
				old.ResultJSON = actualBoundaryCalls(t)[0].ResultJSON
			case "replay":
				alt.Messages[3].Replay = &llm.ProviderReplay{}
			case "text":
				alt.Messages[1].Content = "public preface"
			case "image":
				alt.Messages[2].Images = []llm.ImagePart{{}}
			case "unexpected result":
				alt.Messages[2].ToolResults = []llm.ToolResult{{ToolCallID: call.CallID, Content: strings.Replace(receipt, "warnings", "errors", 1)}}
			case "tiny":
				old.PayloadJSON = "{}"
				alt.Messages[1].ToolCalls = []llm.ToolCall{{Name: call.ToolName, ID: call.CallID, Arguments: json.RawMessage(old.PayloadJSON)}}
			case "last round":
				alt.Messages = alt.Messages[:3]
				batch = batch[:1]
			}
			batch[0].Calls = []domain.SupervisorToolCall{old}
			if tc == "mixed" {
				batch[0].Calls = append(batch[0].Calls, control)
			}
			if !reflect.DeepEqual(alt, supervisorSchedulingContext(alt, full, batch, "session")) {
				t.Fatal("unsafe scheduling projection")
			}
		})
	}
}
