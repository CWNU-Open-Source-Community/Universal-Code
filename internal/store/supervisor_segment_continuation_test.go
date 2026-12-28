package store

import (
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runmutation"
)

func prepareSupervisorSegment(t *testing.T, rejectedAt ...int) (*SQLiteStore, domain.Run, domain.SupervisorCheckpoint) {
	t.Helper()
	ctx := t.Context()
	st, run := newThreadTaskTest(t)
	inputID := queueThreadTask(t, st, run, "native")
	_, lease := prepareThreadTask(t, st, run, 1)
	cp := beginThreadTask(t, st, lease, inputID)
	native := 0
	for i := 1; i <= domain.MaxSupervisorToolRounds; i++ {
		a := startToolRepairModel(t, st, cp, 0, native)
		a.Outcome = llm.OutcomeSuccess
		if len(rejectedAt) > 0 && rejectedAt[0] == i {
			rejectedAt = rejectedAt[1:]
			var err error
			cp, err = st.RecordSupervisorToolFeedback(ctx, cp, a, rejectedTestResponse(), "correct this batch")
			if err != nil {
				t.Fatal(err)
			}
			continue
		}
		native++
		call := toolRepairNote(t, cp)
		key := runmutation.SupervisorToolOperationKey(cp.RunID, cp.NextTurn, call.Name, string(call.Arguments))
		var err error
		call.ID, err = runmutation.SupervisorToolCallID(key, native)
		if err != nil {
			t.Fatal(err)
		}
		cp, err = st.RecordSupervisorModelCompleted(ctx, cp, a, llm.ChatResponse{ToolCalls: []llm.ToolCall{call}, Usage: llm.Usage{InputTokens: 1, OutputTokens: 1, TotalTokens: 2}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.RecordSupervisorToolExecutionStarted(ctx, cp, call.ID); err != nil {
			t.Fatal(err)
		}
		if i == domain.MaxSupervisorToolRounds {
			if _, _, advanced, err := st.AdvanceSupervisorToolSegment(ctx, cp); err != nil || advanced {
				t.Fatalf("pending tool advanced=%t err=%v", advanced, err)
			}
		}
		if _, _, err := st.RecordSupervisorToolResult(ctx, cp, domain.SupervisorToolResult{CallID: call.ID, Status: domain.SupervisorToolCompleted, ResultJSON: `{"status":"completed"}`, CompletedAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
	}
	return st, run, cp
}

func TestAdvanceSupervisorToolSegmentValidatesCorrectedRejections(t *testing.T) {
	ctx := t.Context()
	st, _, cp := prepareSupervisorSegment(t, 8, 11)
	next, _, advanced, err := st.AdvanceSupervisorToolSegment(ctx, cp)
	if err != nil || !advanced || next.TotalTokens != cp.TotalTokens {
		t.Fatalf("completed corrections did not continue: advanced=%t err=%v", advanced, err)
	}
	if calls, err := st.ToolBoundaryContextCalls(ctx, next); err != nil || len(calls) != domain.MaxSupervisorToolRounds-2 {
		t.Fatalf("expected only executed calls, got %d: %v", len(calls), err)
	}
	st, _, cp = prepareSupervisorSegment(t, 8, domain.MaxSupervisorToolRounds)
	if _, _, advanced, err := st.AdvanceSupervisorToolSegment(ctx, cp); err != nil || advanced {
		t.Fatalf("last rejected batch advanced=%t err=%v", advanced, err)
	}
}

func TestAdvanceSupervisorToolSegmentRequiresSettledLedgerAndAtomicHandoff(t *testing.T) {
	ctx := t.Context()
	st, run, cp := prepareSupervisorSegment(t)
	stale := cp
	stale.LeaseGeneration++
	if _, _, advanced, err := st.AdvanceSupervisorToolSegment(ctx, stale); apperror.CodeOf(err) != apperror.CodeConflict || advanced {
		t.Fatalf("stale lease advanced=%t err=%v", advanced, err)
	}
	if _, err := st.db.ExecContext(ctx, `CREATE TRIGGER fail_next_segment BEFORE INSERT ON run_events
		WHEN NEW.type='agent.turn_started' AND json_extract(NEW.payload_json,'$.tool_boundary_continuation')=1
		BEGIN SELECT RAISE(ABORT, 'injected next segment failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, _, advanced, err := st.AdvanceSupervisorToolSegment(ctx, cp); err == nil || !strings.Contains(err.Error(), "injected next segment failure") || advanced {
		t.Fatalf("expected a late rollback, advanced=%t err=%v", advanced, err)
	}
	unchanged, ok, err := st.GetSupervisorCheckpoint(ctx, run.ID)
	if err != nil || !ok || unchanged != cp {
		t.Fatalf("failed handoff changed the active checkpoint: %+v %v", unchanged, err)
	}
	if history, err := st.ListSessionMessages(ctx, run.SessionID, true); err != nil || len(history) != 0 {
		t.Fatalf("failed handoff committed %d messages: %v", len(history), err)
	}
	if _, err := st.db.ExecContext(ctx, "DROP TRIGGER fail_next_segment"); err != nil {
		t.Fatal(err)
	}
	next, user, advanced, err := st.AdvanceSupervisorToolSegment(ctx, cp)
	if err != nil || !advanced || next.AttemptID == cp.AttemptID || next.NextTurn != cp.NextTurn+1 || next.TotalTokens != cp.TotalTokens ||
		next.PendingInput != cp.PendingInput || user.Content != cp.PendingInput || next.LeaseID != cp.LeaseID || next.LeaseGeneration != cp.LeaseGeneration {
		t.Fatalf("atomic handoff failed: advanced=%t next=%+v err=%v", advanced, next, err)
	}
	if _, _, advanced, err := st.AdvanceSupervisorToolSegment(ctx, cp); apperror.CodeOf(err) != apperror.CodeConflict || advanced {
		t.Fatalf("old attempt advanced=%t err=%v", advanced, err)
	}
	ledger, err := st.ListRunEvents(ctx, run.ID)
	if err != nil || countRunEventType(ledger, events.AgentTurnCompletedEvent) != 1 || countRunEventType(ledger, events.ModelCompletedEvent) != domain.MaxSupervisorToolRounds ||
		countRunEventType(ledger, events.SupervisorActionEvent) != 0 {
		t.Fatalf("unexpected model or lifecycle events: %v", err)
	}
	if calls, err := st.ToolBoundaryContextCalls(ctx, next); err != nil || len(calls) != domain.MaxSupervisorToolRounds {
		t.Fatalf("restart ledger has %d tool calls: %v", len(calls), err)
	}
}
