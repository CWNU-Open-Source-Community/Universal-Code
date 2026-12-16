package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/approval"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/fileedit"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runmutation"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

func TestSupervisorLargeWorkspaceChangeLedger(t *testing.T) {
	f := newProgressToolFixture(t)
	ctx := t.Context()
	const prefix = `{"version":"agent-code-tools.v1","action":"create","path":"large.html","expected_sha256":"missing","content":"`
	const suffix = `"}`
	content := strings.Repeat("<", domain.MaxSupervisorFileWriteBytes-len(prefix)-len(suffix))
	payload := json.RawMessage(prefix + content + suffix)
	cp, id := f.beginCall(t, "workspace_change", payload)
	if started, err := f.st.RecordSupervisorToolExecutionStarted(ctx, cp, id); err != nil || !started {
		t.Fatalf("start large change: started=%t err=%v", started, err)
	}
	scope := f.scope
	scope.InvocationID = id
	scope.OperationKey = runmutation.SupervisorToolOperationKey(f.run.ID, cp.NextTurn, "workspace_change", string(payload))
	result, err := f.executor.ExecuteAgentCode(ctx, scope, toolgateway.WorkspaceChangeTool, payload)
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(f.root, "large.html"))
	if err != nil || string(got) != content {
		t.Fatalf("large create wrote %d bytes: %v", len(got), err)
	}
	recorded := f.recordResult(t, cp, id, domain.SupervisorToolCompleted, "",
		f.envelope(t, "workspace_change", result.JSON, result.Metadata))
	if err := f.st.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(f.path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	rounds, err := reopened.ListSupervisorToolRounds(ctx, cp)
	if err != nil || len(rounds) != 1 || len(rounds[0].Calls) != 1 || !rounds[0].Complete() {
		t.Fatalf("large tool round did not survive reopen: %v", err)
	}
	call := rounds[0].Calls[0]
	if call.CallID != id || call.PayloadJSON != string(payload) || call.AuthorityJSON != string(f.authority) || call.ResultJSON != recorded.ResultJSON {
		t.Fatal("reopening changed the tool identity, arguments, authority or receipt")
	}
	if _, replayed, err := reopened.RecordSupervisorToolResult(ctx, cp, domain.SupervisorToolResult{
		CallID: id, Status: call.Status, ResultJSON: call.ResultJSON, CompletedAt: *call.CompletedAt,
	}); err != nil || !replayed {
		t.Fatalf("exact result replay=%t err=%v", replayed, err)
	}
}

func TestSupervisorLargeEditProposalEvent(t *testing.T) {
	for _, tc := range []struct {
		name    string
		repeats int
		omit    bool
	}{
		{"fits", 38 * 1024, false},
		{"oversize", 42 * 1024, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			st, run, first, _, _ := atomicFileReviewFixture(t)
			workspace, err := st.GetWorkspaceByID(ctx, first.WorkspaceID)
			if err != nil {
				t.Fatal(err)
			}
			// Both versions fit the file bound. The JSON-escaped diff alone
			// crosses the event limit in the second case.
			before, after := strings.Repeat("<a>", tc.repeats), strings.Repeat("<b>", tc.repeats)
			if err := os.WriteFile(filepath.Join(workspace.RootPath, "large.svg"), []byte(before), 0600); err != nil {
				t.Fatal(err)
			}
			edit, err := fileedit.NewManager(st).Propose(ctx, fileedit.Proposal{SessionID: run.SessionID, WorkspaceID: workspace.ID,
				WorkspaceRoot: workspace.RootPath, Path: "large.svg", Operation: fileedit.OperationReplace,
				ExpectedOriginalHash: fileedit.HashText(before), ProposedText: after})
			if err != nil {
				t.Fatal(err)
			}
			var raw string
			if err := st.db.QueryRowContext(ctx, `SELECT payload_json FROM run_events WHERE run_id=? AND type=? AND subject_id=?`,
				run.ID, events.FileEditProposedEvent, edit.ID).Scan(&raw); err != nil {
				t.Fatal(err)
			}
			var event map[string]any
			if err := json.Unmarshal([]byte(raw), &event); err != nil || len(raw) > maxStoreJSONPayloadBytes ||
				event["original_hash"] != fileedit.HashText(before) || event["proposed_hash"] != fileedit.HashText(after) {
				t.Fatalf("invalid proposal event: size=%d err=%v", len(raw), err)
			}
			if tc.omit {
				if _, present := event["diff"]; present || event["diff_omitted"] != true ||
					event["diff_bytes"] != float64(len(edit.Diff)) || event["diff_sha256"] != session.ContentSHA256(edit.Diff) {
					t.Fatal("oversized proposal did not retain the exact diff identity")
				}
			} else if event["diff"] != edit.Diff || event["diff_omitted"] != nil {
				t.Fatal("an in-budget diff was lost")
			}
			record, err := st.GetApprovalByProposal(ctx, edit.ID)
			if err != nil || record.Status != approval.StatusPending {
				t.Fatalf("missing pending approval: %v", err)
			}
			request := approval.DecisionRequest{ProposalID: edit.ID, Action: approval.ActionApprove, ReviewedBy: "file_edit_review",
				IdempotencyKey: approval.ReviewIdempotencyKey(fileedit.ApprovalToolName(edit), edit.ID, approval.ActionApprove)}
			for _, wantReplay := range []bool{false, true} {
				got, replayed, err := st.CommitFileEditReview(ctx, edit, record, request)
				if err != nil || replayed != wantReplay || got.Status != fileedit.StatusApproved ||
					got.OriginalText != before || got.ProposedText != after || got.Diff != fileedit.UnifiedDiff(edit.Path, before, after) {
					t.Fatalf("review lost immutable proposal data: replay=%t err=%v", replayed, err)
				}
			}
		})
	}
}
