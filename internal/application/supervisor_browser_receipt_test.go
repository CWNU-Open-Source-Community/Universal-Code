package application

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

func TestSupervisorBrowserFailureSurvivesBothReceiptPathsWithoutNativeDiagnostics(t *testing.T) {
	for _, tc := range []struct {
		code, message, reason, action string
	}{
		{"FAILED_PRECONDITION", "browser_target_changed: private-diagnostic", "browser_target_changed", "browser_snapshot"},
		{"FAILED_PRECONDITION", "private-diagnostic", "browser_action_failed", "browser_status"},
		{"outcome_unknown", "browser_target_changed: private-diagnostic", "outcome_unknown", "Do not automatically repeat"},
	} {
		t.Run(tc.reason, func(t *testing.T) {
			round := segmentReceiptRound(t, 1, 1, func(int) string { return "" })
			call := &round.Calls[0]
			call.ToolName, call.PayloadJSON = "browser_click", `{"version":"browser_click.v2","snapshot_id":"snap-1","element_ref":"ref-2"}`
			call.Status, call.ErrorCode = domain.SupervisorToolFailed, tc.code
			raw, err := marshalSupervisorToolResultEnvelope(supervisorToolResultEnvelope{
				Version: supervisorToolResultVersion, Tool: call.ToolName, Status: string(call.Status),
				Code: tc.code, Message: tc.message, Stderr: `C:\private-diagnostic\trace.log`,
				Stdout: `{"untrusted":"private-diagnostic"}`, Metadata: map[string]string{"status": "private-diagnostic"},
			})
			if err != nil {
				t.Fatal(err)
			}
			call.ResultJSON = string(raw)
			segment, err := supervisorSegmentReceiptPlan([]domain.SupervisorToolRound{round}, 1, 32768, "receipt-attempt")
			if err != nil {
				t.Fatal(err)
			}
			plan, err := minimalSupervisorBoundaryReceipt(round.Calls, "receipt-session", "receipt-attempt")
			if err != nil {
				t.Fatal(err)
			}
			boundary, err := supervisorBoundaryReceiptContent(plan, 32768, nil, false)
			if err != nil {
				t.Fatal(err)
			}
			for _, content := range []string{segment.ReceiptContent, boundary} {
				if strings.Contains(content, "private-diagnostic") || strings.Contains(content, "snap-1") || strings.Contains(content, "ref-2") || !strings.Contains(content, tc.reason) ||
					!strings.Contains(content, tc.action) || !strings.Contains(content, "expected_sha256") || !strings.Contains(content, tc.code) {
					t.Fatalf("unhelpful or unsafe browser failure: %s", content)
				}
			}
			if call.ResultJSON != string(raw) {
				t.Fatal("historical projection mutated sealed evidence")
			}
		})
	}
}

func TestSupervisorBrowserFailureReceiptsKeepOnlySafeWorkspaceTargets(t *testing.T) {
	payloads := []string{
		`{"version":"browser_navigate.v2","workspace_path":"out/first.html"}`,
		`{"version":"browser_navigate.v2","workspace_path":"out/second.svg"}`,
		`{"version":"browser_navigate.v2","workspace_path":"C:/private-diagnostic/index.html"}`,
		`{"version":"browser_navigate.v2","workspace_path":"../private-diagnostic.svg"}`,
		`{"version":"browser_navigate.v2","workspace_path":"out/token=private-diagnostic.html"}`,
		`{"version":"browser_navigate.v2","url":"https://example.org/?token=private-diagnostic"}`,
		`{"version":"browser_navigate.v2","workspace_path":"private-diagnostic.html","url":"https://example.org/"}`,
	}
	round := segmentReceiptRound(t, 1, len(payloads), func(int) string { return "" })
	for i := range round.Calls {
		call := &round.Calls[i]
		call.ToolName, call.PayloadJSON = "browser_navigate", payloads[i]
		call.Status, call.ErrorCode = domain.SupervisorToolFailed, "FAILED_PRECONDITION"
		raw, err := marshalSupervisorToolResultEnvelope(supervisorToolResultEnvelope{
			Version: supervisorToolResultVersion, Tool: call.ToolName, Status: string(call.Status),
			Code: call.ErrorCode, Message: "browser_preview_failed: private-diagnostic",
		})
		if err != nil {
			t.Fatal(err)
		}
		call.ResultJSON = string(raw)
	}
	segment, err := supervisorSegmentReceiptPlan([]domain.SupervisorToolRound{round}, 1, 32768, "receipt-attempt")
	if err != nil {
		t.Fatal(err)
	}
	plan, err := minimalSupervisorBoundaryReceipt(round.Calls, "receipt-session", "receipt-attempt")
	if err != nil {
		t.Fatal(err)
	}
	boundary, err := supervisorBoundaryReceiptContent(plan, 32768, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{segment.ReceiptContent, boundary} {
		if !strings.Contains(content, `"workspace_path":"out/first.html"`) || !strings.Contains(content, `"workspace_path":"out/second.svg"`) ||
			strings.Count(content, `"workspace_path":`) != 2 || strings.Contains(content, "private-diagnostic") || strings.Contains(content, "token=") {
			t.Fatalf("missing safe targets or leaked navigation data: %s", content)
		}
	}
}

func TestSupervisorBrowserLayoutOmittedWholeInBothReceiptPaths(t *testing.T) {
	raw := `{"version":"agent-browser-runtime.v1","snapshot_id":"old-snapshot","document_epoch":4,"canonical_url":"https://example.org","untrusted_evidence":true,"layout":{"truncated":false,"nodes":[{"id":"one"},{"id":"two"},{"id":"three"},{"id":"four"}],"viewport":{"width":390,"height":844}},"elements":[{"ref":"old-ref","role":"button","name":"Delete"}]}`
	call := segmentReceiptCall(t, 1, 1, raw)
	call.ToolName = "browser_snapshot"
	call.PayloadJSON = `{"version":"browser_snapshot.v2"}`
	envelope, err := marshalSupervisorToolResultEnvelope(supervisorToolResultEnvelope{Version: supervisorToolResultVersion, Tool: call.ToolName, Status: "completed", Stdout: raw})
	if err != nil {
		t.Fatal(err)
	}
	call.ResultJSON = string(envelope)
	before := call.ResultJSON
	projection, ok := supervisorSegmentReceiptProjection(call)
	if !ok {
		t.Fatal("snapshot projection unavailable")
	}
	check := func(value any) {
		t.Helper()
		object, ok := value.(map[string]any)
		if !ok || object["layout_omitted"] != true || object["browser_references_historical"] != true || object["layout"] != nil || object["snapshot_id"] != "old-snapshot" {
			t.Fatalf("historical layout became a partial current observation: %+v", value)
		}
	}
	check(projection)
	plan, err := minimalSupervisorBoundaryReceipt([]domain.SupervisorToolCall{call}, "receipt-session", "receipt-attempt")
	if err != nil {
		t.Fatal(err)
	}
	content, err := supervisorBoundaryReceiptContent(plan, 32768, nil, false)
	if err != nil {
		t.Fatal(err)
	}
	entries := boundaryBudgetEntries(t, content)
	entry := entries[call.CallID]
	check(entry["result"])
	if entry["original_result"] == nil || !strings.Contains(content, "expected_sha256") || call.ResultJSON != before || !json.Valid([]byte(call.ResultJSON)) {
		t.Fatal("exact sealed readback lost or changed")
	}
	// The native pair still carries the full, fresh layout; receipt projection
	// must not change the source or the normal provider input.
	projected, err := supervisorToolContextResult(call)
	var native supervisorToolResultEnvelope
	if err != nil || json.Unmarshal([]byte(projected), &native) != nil || native.Stdout != raw {
		t.Fatal("fresh native snapshot was altered by historical projection")
	}
}
