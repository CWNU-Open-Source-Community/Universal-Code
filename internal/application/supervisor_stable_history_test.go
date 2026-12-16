package application

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

func TestSupervisorBoundaryStableAppliedHistory(t *testing.T) {
	approved := actualBoundaryCalls(t)[0]
	later := approved
	later.Turn++
	later.AttemptID, later.CallID = "later-attempt", "later-proposal"
	blockers := []domain.SupervisorToolCall{later}
	for _, replayed := range []bool{false, true} {
		applied := approved
		digest := strings.Repeat("a", 64)
		applied.ResultJSON = boundaryBudgetCall(t, applied.CallID, applied.ToolName, map[string]any{
			"version": "agent-code-tools.v1", "status": "applied", "operation": "replace",
			"edit_id": "edit-written", "path": "index.html", "proposed_sha256": digest,
			"file_written": !replayed, "replayed": replayed, "diff": "optional details",
		}).ResultJSON
		plan, err := minimalSupervisorBoundaryReceipt([]domain.SupervisorToolCall{applied}, "session", "history")
		if err != nil {
			t.Fatal(err)
		}
		if !supervisorReceiptApplyPriorityCalls(plan.Calls, blockers).Superseded[supervisorReceiptCallKey(applied)] {
			t.Fatal("later proposal must supersede the earlier change on the same path")
		}
		before, beforeTokens, err := supervisorBoundaryReceiptContentAndTokens(plan, 20000, nil, false)
		if err != nil {
			t.Fatal(err)
		}
		after, afterTokens, err := supervisorBoundaryReceiptContentAndTokens(plan, 20000, blockers, false)
		if err != nil {
			t.Fatal(err)
		}
		if before != after || before != plan.Content || beforeTokens != afterTokens || beforeTokens != plan.BaselineTokens {
			t.Fatalf("applied history changed (replayed=%v): before %d bytes/%d tokens, after %d bytes/%d tokens",
				replayed, len(before), beforeTokens, len(after), afterTokens)
		}
		entry := boundaryBudgetEntries(t, before)[applied.CallID]
		effect, _ := entry["observation"].(map[string]any)
		if effect["effect"] != "recorded_applied" || effect["edit_status"] != "applied" || effect["edit_id"] != "edit-written" ||
			effect["path"] != "index.html" || effect["proposed_sha256"] != digest || effect["file_written"] != !replayed || effect["replayed"] != replayed {
			t.Fatalf("lost exact file observation: %v", effect)
		}
		ref, _ := entry["original_result"].(map[string]any)
		want := domain.SupervisorToolResultReference(applied)
		if ref["source_id"] != want.SourceID || ref["part"] != want.Part || ref["expected_sha256"] != want.ExpectedSHA256 || entry["result_sha256"] != want.ExpectedSHA256 {
			t.Fatalf("lost exact readback: %v", ref)
		}
	}
}

func TestSupervisorBoundaryStableHistoryDoesNotRestoreSupersededProposal(t *testing.T) {
	calls := actualBoundaryCalls(t)
	old, other := calls[0], calls[1]
	newer := old
	newer.Turn++
	newer.AttemptID, newer.CallID = "later-attempt", "later-proposal"
	var envelope supervisorToolResultEnvelope
	if err := json.Unmarshal([]byte(old.ResultJSON), &envelope); err != nil {
		t.Fatal(err)
	}
	var result map[string]any
	if err := json.Unmarshal([]byte(envelope.Stdout), &result); err != nil {
		t.Fatal(err)
	}
	// Even with matching compatibility arguments, the latest review state wins.
	result["status"], result["apply_authorized"], result["review_required"] = "proposed", false, true
	envelope.Metadata["status"] = "proposed"
	envelope.Stdout = stringMustMarshal(result)
	newer.ResultJSON = stringMustMarshal(envelope)
	plan, err := minimalSupervisorBoundaryReceipt([]domain.SupervisorToolCall{old, other, newer}, "session", "history")
	if err != nil {
		t.Fatal(err)
	}
	priority := supervisorReceiptApplyPriorityCalls(plan.Calls, nil)
	if !priority.Superseded[supervisorReceiptCallKey(old)] || priority.Priority[supervisorReceiptCallKey(old)] || priority.Priority[supervisorReceiptCallKey(newer)] {
		t.Fatal("a superseded or unauthorized proposal gained apply priority")
	}
	for _, contractsOnly := range []bool{true, false} {
		content, err := supervisorBoundaryReceiptContent(plan, 20000, nil, contractsOnly)
		if err != nil {
			t.Fatal(err)
		}
		entries := boundaryBudgetEntries(t, content)
		if entries[old.CallID]["result"] != nil || contractsOnly && entries[newer.CallID]["result"] != nil {
			t.Fatalf("restored a superseded or unauthorized contract (contractsOnly=%v)", contractsOnly)
		}
		effect, _ := entries[newer.CallID]["observation"].(map[string]any)
		if effect["effect"] != "proposal_only" || effect["edit_status"] != "proposed" ||
			effect["apply_authorized_at_observation"] != false || effect["review_required_at_observation"] != true {
			t.Fatalf("lost the pending review observation: %v", effect)
		}
		if !contractsOnly {
			detail, _ := entries[newer.CallID]["result"].(map[string]any)
			if detail["status"] != "proposed" || detail["apply_authorized"] != false || detail["review_required"] != true {
				t.Fatalf("expanded history lost the pending review state: %v", detail)
			}
		}
		if boundaryCompleteContracts(t, content, []domain.SupervisorToolCall{other}) != 1 {
			t.Fatal("lost the unrelated approved contract")
		}
	}
}
