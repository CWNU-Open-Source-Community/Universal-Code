package application_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/fileedit"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

func TestThreadToolFeedbackOversizedRunCodeSwitchesToReviewedWorkspaceChange(t *testing.T) {
	// Fewer than 16K characters, more than 16 KiB in UTF-8. The oversized
	// program cannot run, but the requested file fits workspace_change.
	const path = "report.txt"
	body := "Verified report\n" + strings.Repeat("长内容\n", 1800)
	program := `{"code":"return 'private-program-` + strings.Repeat("界", 5500) + `';"}`
	st, run, root, input := toolBoundaryFixture(t, domain.Budget{MaxTurns: 4, MaxToolCalls: 2})
	input.Content = "Create report.txt, wait for my approval, then verify its first line."
	provider := &scriptedToolProvider{responses: []*llm.ChatResponse{
		toolResponse("try-1", "run_code", program),
		toolResponse("try-2", "run_code", program),
		toolResponse("try-3", "run_code", program),
		toolResponse("try-4", "run_code", program),
		toolResponse("create", "workspace_change", e2eChangeCreatePayload(path, body)),
		textResponse(rootActionResponse(domain.RootActionWait, "Review report.txt.", "", "File approval required")),
		toolResponse("bad-read-1", "workspace_read", `{"version":"agent-code-tools.v1","path":"private-read","start_line":"one","end_line":1}`),
		toolResponse("bad-read-2", "workspace_read", `{"version":"agent-code-tools.v1","path":"private-read","start_line":1,"end_line":false}`),
		toolResponse("verify", "workspace_read", e2eReadPayload(path, 1, 1)),
		textResponse(rootActionResponse(domain.RootActionFinish, "The approved report was written and verified.", "Verified", "")),
	}}
	turns := toolBoundaryServiceWithPolicy(st, st, provider, &fileOperationPolicy{review: true})
	if _, err := turns.Execute(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	requests := provider.Requests()
	if len(requests) != 6 || !hasToolSpec(requests[0], "run_code") {
		t.Fatalf("did not reach approval after four rejected programs: calls=%d", len(requests))
	}
	for _, req := range requests[1:5] {
		requireToolFeedback(t, req, "run_code", "16384", "read-only", "workspace_change")
		if !hasToolSpec(req, "workspace_change") || hasToolResults(req) {
			t.Fatal("rejected program acquired an execution result or lost the alternative tool")
		}
	}
	target := filepath.Join(root, path)
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("proposal changed the workspace before approval: %v", err)
	}
	edit := approveBoundaryEdit(t, st, run)
	if edit.Status != fileedit.StatusProposed || edit.ProposedHash != fileedit.HashText(body) {
		t.Fatalf("unexpected pending edit: status=%q expectedHash=%t", edit.Status, edit.ProposedHash == fileedit.HashText(body))
	}
	// A large change and its diff can exceed the native context window.
	// The segment receipt must identify the exact same pending proposal.
	proposal := requests[5]
	sawProposal := hasToolResult(proposal, edit.ID) && hasToolResult(proposal, edit.ProposedHash)
	for _, msg := range proposal.Messages {
		if strings.Contains(msg.Content, "tool-segment-receipt-") && strings.Contains(msg.Content, edit.ID) &&
			strings.Contains(msg.Content, edit.ProposedHash) && strings.Contains(msg.Content, "proposal_only") {
			sawProposal = true
		}
	}
	if !sawProposal {
		t.Fatalf("model lost the pending proposal: native=%t receiptedRounds=%q", hasToolResults(proposal), proposal.Metadata["context_segment_receipted_rounds"])
	}
	resume := application.ApprovalContinuationRequest{RunID: run.ID, Kind: "file_edit", ProposalID: edit.ID}
	done := turns.ResumeApproval(t.Context(), resume)
	requests = provider.Requests()
	if done.State != "completed" || !done.ToolCalled || done.Replayed || len(requests) != 10 {
		t.Fatalf("approval continuation=%+v calls=%d", done, len(requests))
	}
	for _, req := range requests[7:9] {
		requireToolFeedback(t, req, "workspace_read")
	}
	if !hasToolResult(requests[9], "Verified report") || len(requests[9].Tools) != 0 {
		t.Fatal("the final model decision lost the read receipt or could exceed the two-call budget")
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != body {
		t.Fatalf("reviewed file differs: bytes=%d want=%d err=%v", len(got), len(body), err)
	}
	if again := turns.ResumeApproval(t.Context(), resume); !again.Replayed || again.HandoffID != done.HandoffID || len(provider.Requests()) != 10 {
		t.Fatalf("approval replay repeated work: %+v", again)
	}
	usage, err := st.GetToolCallUsage(t.Context(), run.ID)
	if err != nil || usage.Consumed != 2 || usage.Remaining != 0 {
		t.Fatalf("only the proposal and verification should use tool budget: %+v err=%v", usage, err)
	}
	assertNoRejectedToolInput(t, st, run, requests, "private-program-", "private-read")
	assertOneBoundaryTranscriptInput(t, st, input.ThreadID, input.Content)
}
