package application

import (
	"encoding/json"
	"maps"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

func TestLargeEditReceiptKeepsApplyInputsAndDurableReference(t *testing.T) {
	for _, tc := range []struct {
		name           string
		diff           string
		gatewayOmitted bool
	}{
		{"short", "+hello", false},
		{"provider", strings.Repeat("笔<&>", 4500), false},
		{"gateway", strings.Repeat("笔", toolgateway.MaxResultStdoutBytes/3+1), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			digest := strings.Repeat("d", 64)
			args := map[string]string{"edit_id": "e-1", "expected_proposed_sha256": digest, "expected_original_sha256": "missing"}
			edit := map[string]any{"version": toolgateway.AgentCodeRegistryVersion, "edit_id": "e-1", "status": "proposed",
				"path": "notes.html", "proposed_sha256": digest, "review_required": true, "apply_authorized": false,
				"apply_arguments": args, "diff": tc.diff}
			raw, err := marshalAgentCodeEditResult(edit)
			if err != nil || len(raw) > toolgateway.MaxResultStdoutBytes || !json.Valid(raw) {
				t.Fatalf("invalid gateway response: bytes=%d err=%v", len(raw), err)
			}
			if strings.Contains(string(raw), "diff_omitted") != tc.gatewayOmitted {
				t.Fatal("unexpected gateway omission")
			}
			call := domain.SupervisorToolCall{RunID: "test-run", Turn: 1, AttemptID: "attempt", CallID: "file-edit", ToolName: "workspace_change", Status: domain.SupervisorToolCompleted}
			initial, err := marshalSupervisorToolResultEnvelope(supervisorToolResultEnvelope{
				Version: supervisorToolResultVersion, Tool: call.ToolName, Status: string(call.Status), Stdout: string(raw)})
			if err != nil {
				t.Fatal(err)
			}
			call.ResultJSON = string(initial)
			got, err := supervisorToolContextResult(call)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := llm.NormalizeToolResult(llm.ToolResult{ToolCallID: call.CallID, Content: got}); err != nil {
				t.Fatal(err)
			}
			var envelope supervisorToolResultEnvelope
			var result struct {
				ApplyArguments map[string]string         `json:"apply_arguments"`
				Diff           string                    `json:"diff"`
				Omitted        bool                      `json:"diff_omitted"`
				Original       domain.HistoryReadRequest `json:"original_result"`
				Review         bool                      `json:"review_required"`
				Authorized     *bool                     `json:"apply_authorized"`
			}
			if json.Unmarshal([]byte(got), &envelope) != nil || json.Unmarshal([]byte(envelope.Stdout), &result) != nil ||
				result.Authorized == nil || *result.Authorized || !result.Review || !maps.Equal(args, result.ApplyArguments) {
				t.Fatal("proposal state or exact apply arguments lost")
			}
			if tc.name == "provider" {
				if len(initial) <= llm.MaxProviderToolResultSize || result.Original != domain.SupervisorToolResultReference(call) {
					t.Fatal("expected exact readback of the oversized sealed result")
				}
			} else if got != call.ResultJSON {
				t.Fatal("small native result changed")
			}
			if tc.name == "short" && (result.Diff != tc.diff || result.Omitted) || tc.name != "short" && (!result.Omitted || result.Diff != "") {
				t.Fatal("inconsistent diff projection")
			}
		})
	}
}

func TestOversizedSupervisorResultHasExactReadbackAndNoClippedOutput(t *testing.T) {
	call := domain.SupervisorToolCall{RunID: "run", Turn: 2, AttemptID: "attempt", CallID: "command", ToolName: "command_run",
		Status: domain.SupervisorToolFailed, ErrorCode: "tool_error", ResultJSON: `{"stdout":"` + strings.Repeat("文", 24000) + `"}`}
	got, err := supervisorToolContextResult(call)
	if err != nil {
		t.Fatal(err)
	}
	var receipt supervisorSegmentReceiptCall
	if json.Unmarshal([]byte(got), &receipt) != nil || len(got) > llm.MaxProviderToolResultSize || strings.Contains(got, "文") ||
		!receipt.DetailsOmitted || receipt.ErrorCode != call.ErrorCode || receipt.Status != string(call.Status) ||
		receipt.OriginalResult != domain.SupervisorToolResultReference(call) || receipt.ResultSHA256 != receipt.OriginalResult.ExpectedSHA256 {
		t.Fatal("oversized result lost the recorded status or exact readback")
	}
}
