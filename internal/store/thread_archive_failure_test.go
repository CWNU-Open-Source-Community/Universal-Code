package store

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runmutation"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

func TestThreadArchiveClosesOnlyTheFailedInputAndPreservesQueuedFollowups(t *testing.T) {
	ctx := t.Context()
	st, run := newThreadTaskTest(t)
	first := queueThreadTask(t, st, run, "failed")
	second := queueThreadTask(t, st, run, "followup")
	op, lease := prepareThreadTask(t, st, run, 2)
	cp := beginThreadTask(t, st, lease, first)
	if _, err := st.FailSupervisorTurn(ctx, cp, "interrupted before completion", 0); err != nil {
		t.Fatal(err)
	}
	endThreadTask(t, st, op, lease, true, 0)
	thread, err := st.GetThreadByRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	archive := func() domain.Thread {
		t.Helper()
		got, err := st.TransitionThreadWithOperationKey(ctx, thread.ID, domain.ThreadArchive,
			thread.Version, "test_operator", "archive-failed-input", time.Now().UTC())
		if err != nil || got.Status != domain.ThreadArchived {
			t.Fatalf("archive: %v status=%s", err, got.Status)
		}
		return got
	}
	archived := archive()
	if replayed := archive(); replayed.Version != archived.Version {
		t.Fatal("archive replay changed the thread")
	}
	if _, err := st.TransitionThread(ctx, thread.ID, domain.ThreadRestore,
		archived.Version, "test_operator", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if actual, err := st.GetRun(ctx, run.ID); err != nil || actual.Status != domain.RunPaused {
		t.Fatalf("restored run status=%s err=%v", actual.Status, err)
	}
	if root, found, err := st.GetRootAgent(ctx, run.ID); err != nil || !found || root.Status != domain.AgentWaiting || root.ActiveAttemptID != "" {
		t.Fatalf("restored agent status=%s found=%t err=%v", root.Status, found, err)
	}
	failure, found, err := st.GetThreadTurnFailure(ctx, run.ID, first)
	if err != nil || !found || failure.HandoffOperationID != op.ID || failure.AttemptID != cp.AttemptID {
		t.Fatalf("missing failed turn: %+v found=%t err=%v", failure, found, err)
	}
	if followup, err := st.GetOperatorSteering(ctx, second); err != nil || followup.Status != domain.OperatorSteeringPending {
		t.Fatalf("queued followup changed: status=%s err=%v", followup.Status, err)
	}
	messages, err := st.ListThreadMessagesPage(ctx, thread.ID, true, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	committed, pending := 0, 0
	for _, message := range messages {
		if message.Role == "user" && message.Status == "committed" {
			committed++
		}
		if message.Role == "user" && message.Status == "pending" && message.ID == second {
			pending++
		}
	}
	if committed != 1 || pending != 1 {
		t.Fatalf("unexpected user inputs after restore: committed=%d pending=%d", committed, pending)
	}
	var events int
	if err := st.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM run_events WHERE run_id=? AND subject_id=? AND source='thread_turn'", run.ID, first).Scan(&events); err != nil || events != 1 {
		t.Fatalf("expected one failure record: count=%d err=%v", events, err)
	}
}

func TestThreadArchiveLeavesFailedDeliveryIntactOnBlocker(t *testing.T) {
	for _, blocker := range []string{"open terminal", "newer lease", "archive write failure"} {
		t.Run(blocker, func(t *testing.T) {
			ctx := t.Context()
			st, run := newThreadTaskTest(t)
			input := queueThreadTask(t, st, run, "failed")
			op, lease := prepareThreadTask(t, st, run, 1)
			cp := beginThreadTask(t, st, lease, input)
			if _, err := st.FailSupervisorTurn(ctx, cp, "failed test turn", 0); err != nil {
				t.Fatal(err)
			}
			endThreadTask(t, st, op, lease, true, 0)
			thread, err := st.GetThreadByRun(ctx, run.ID)
			if err != nil {
				t.Fatal(err)
			}
			now := time.Now().UTC()
			var want string
			switch blocker {
			case "open terminal":
				if err := st.CreateTerminalSession(ctx, TerminalSessionRecord{
					ID: "terminal-archive", ProtocolVersion: "user_terminal_session.v1",
					RunID: run.ID, WorkspaceID: "thread-task-workspace", State: "running",
					Cwd: ".", Columns: 120, Rows: 30, CreatedAt: now, LastActivityAt: now,
				}); err != nil {
					t.Fatal(err)
				}
				want = "terminal Sessions"
			case "newer lease":
				newer := acquireTestRunExecutionLease(t, ctx, st, run.ID)
				if _, _, err := st.ReleaseRunExecutionLease(ctx, newer); err != nil {
					t.Fatal(err)
				}
				want = "quiescent Supervisor boundary"
			case "archive write failure":
				_, err := st.db.ExecContext(ctx, `CREATE TRIGGER reject_archive BEFORE UPDATE OF status ON threads
					WHEN NEW.status='archived' BEGIN SELECT RAISE(ABORT,'injected archive failure'); END`)
				if err != nil {
					t.Fatal(err)
				}
				want = "injected archive failure"
			}
			beforeArchive, err := st.GetRun(ctx, run.ID)
			if err != nil {
				t.Fatal(err)
			}
			_, err = st.TransitionThread(ctx, thread.ID, domain.ThreadArchive, thread.Version, "test_operator", now)
			if err == nil || !strings.Contains(err.Error(), want) {
				t.Fatalf("expected %q, got %v", want, err)
			}
			assertThreadLifecycleUnchanged(t, ctx, st, thread, beforeArchive)
			if _, found, err := st.GetThreadTurnFailure(ctx, run.ID, input); err != nil || found {
				t.Fatalf("unexpected partial settlement: found=%t err=%v", found, err)
			}
			var state string
			if err := st.db.QueryRowContext(ctx, "SELECT status FROM operator_steering_deliveries WHERE message_id=?", input).Scan(&state); err != nil || state != "prepared" {
				t.Fatalf("failed input was changed: state=%q err=%v", state, err)
			}
		})
	}
}

func TestThreadArchiveDistinguishesUnstartedAndUnresolvedTools(t *testing.T) {
	for _, started := range []bool{false, true} {
		label := "not dispatched"
		if started {
			label = "started, no result"
		}
		t.Run(label, func(t *testing.T) {
			ctx := t.Context()
			st, run := newThreadTaskTest(t)
			input := queueThreadTask(t, st, run, "tool")
			op, lease := prepareThreadTask(t, st, run, 1)
			cp := beginThreadTask(t, st, lease, input)
			a := startToolRepairModel(t, st, cp, 0, 0)
			a.Outcome = llm.OutcomeSuccess
			call := toolRepairNote(t, cp)
			payload, err := toolgateway.NormalizeStructuredMemoryPayload(toolgateway.WorkItemCreateTool,
				json.RawMessage(`{"title":"Unsent task"}`))
			if err != nil {
				t.Fatal(err)
			}
			task := llm.ToolCall{Name: string(toolgateway.WorkItemCreateTool), Arguments: payload}
			task.ID, err = runmutation.SupervisorToolCallID(runmutation.SupervisorToolOperationKey(
				cp.RunID, cp.NextTurn, task.Name, string(payload)), 1)
			if err != nil {
				t.Fatal(err)
			}
			cp, err = st.RecordSupervisorModelCompleted(ctx, cp, a, llm.ChatResponse{
				ToolCalls: []llm.ToolCall{call, task}, Usage: llm.Usage{InputTokens: 1, OutputTokens: 1, TotalTokens: 2}})
			if err != nil {
				t.Fatal(err)
			}
			if started {
				if _, err := st.RecordSupervisorToolExecutionStarted(ctx, cp, call.ID); err != nil {
					t.Fatal(err)
				}
			}
			endThreadTask(t, st, op, lease, true, 0)
			// Retry the same prepared input under a new owner. Both calls
			// were recorded by the original owner, before this handoff.
			retry, owner := prepareThreadTask(t, st, run, 1)
			resumed := beginThreadTask(t, st, owner, input)
			if resumed.AttemptID != cp.AttemptID || resumed.LeaseGeneration == cp.LeaseGeneration {
				t.Fatal("test did not recover the original attempt")
			}
			endThreadTask(t, st, retry, owner, true, 0)
			thread, err := st.GetThreadByRun(ctx, run.ID)
			if err != nil {
				t.Fatal(err)
			}
			got, archiveErr := st.TransitionThread(ctx, thread.ID, domain.ThreadArchive,
				thread.Version, "test_operator", time.Now().UTC())
			if started {
				if apperror.CodeOf(archiveErr) != apperror.CodeFailedPrecondition {
					t.Fatalf("unresolved tool was not fenced: %v", archiveErr)
				}
				assertThreadLifecycleUnchanged(t, ctx, st, thread, run)
			} else if archiveErr != nil || got.Status != domain.ThreadArchived {
				t.Fatalf("undispatched tool blocked archive: %v", archiveErr)
			}
			rounds, err := st.ListSupervisorToolRounds(ctx, cp)
			if err != nil || len(rounds) != 1 || len(rounds[0].Calls) != 2 {
				t.Fatalf("tool history lost: %v", err)
			}
			for _, result := range rounds[0].Calls {
				if started && result.Status != domain.SupervisorToolPending {
					t.Fatalf("mixed batch was partially settled: %s", result.ToolName)
				}
				if !started && (result.Status != domain.SupervisorToolFailed || result.ErrorCode != string(apperror.CodeCancelled)) {
					t.Fatalf("unexpected recorded tool status=%s code=%s", result.Status, result.ErrorCode)
				}
			}
		})
	}
}
