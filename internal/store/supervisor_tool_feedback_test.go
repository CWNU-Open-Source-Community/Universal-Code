package store

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
)

func TestSupervisorToolFeedbackRecoversAcrossRetriesAndExecution(t *testing.T) {
	ctx := t.Context()
	f := newProviderReplayFixture(t)
	cp := f.turn.Checkpoint
	check := func(want domain.SupervisorToolFeedback) {
		t.Helper()
		got, err := f.store.SupervisorToolFeedback(ctx, cp)
		if err != nil || got != want {
			t.Fatalf("feedback %+v, want %+v: %v", got, want, err)
		}
	}
	check(domain.SupervisorToolFeedback{})
	response := rejectedTestResponse()
	response.ToolCalls = append(response.ToolCalls, f.response.ToolCalls...)
	response.ToolRequestRejection = llm.NewToolRequestRejection(response.ToolCalls, nil)
	var err error
	// Every response consumes its own model attempt even when MaxAttempts=1.
	for i := 1; i <= 3; i++ {
		a := startToolRepairModel(t, f.store, cp, 0, 0)
		a.Outcome = llm.OutcomeSuccess
		cp, err = f.store.RecordSupervisorToolFeedback(ctx, cp, a, response, "correct this batch")
		if err != nil || cp.TotalTokens != int64(5*i) || cp.RepairPhase != domain.ProtocolRepairNone || cp.RepairReason != "" {
			t.Fatalf("rejection %d: %+v %v", i, cp, err)
		}
	}
	want := domain.SupervisorToolFeedback{ModelAttempt: 3, RejectedRounds: 3, RejectedCalls: 6, Consecutive: 3, Reason: "correct this batch"}
	check(want)

	// A real transport failure consumes a retry in this new request group.
	retry := f.attempt
	retry.Number = 4
	if _, err := f.store.RecordSupervisorModelStarted(ctx, cp, retry); err != nil {
		t.Fatal(err)
	}
	retry.Outcome, retry.ErrorText, retry.RetryPlanned = llm.OutcomeRetryable, "temporary transport error", true
	cp, err = f.store.RecordSupervisorModelFailed(ctx, cp, retry)
	if err != nil {
		t.Fatal(err)
	}
	stale := cp
	if err := f.store.Close(); err != nil {
		t.Fatal(err)
	}
	f.store, err = Open(f.path)
	if err != nil {
		t.Fatal(err)
	}
	expireTestRunExecutionLease(t, ctx, f.store, f.lease)
	replacement, err := f.store.AcquireRunExecutionLease(ctx, domain.AcquireRunExecutionLeaseRequest{
		RunID: cp.RunID, OwnerID: "feedback-recovery", TTL: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := f.store.BeginSupervisorTurn(ctx, replacement.Lease, cp.PendingInput)
	if err != nil || !turn.Recovered || turn.Checkpoint.AttemptID != cp.AttemptID {
		t.Fatalf("recovery %+v %v", turn.Checkpoint, err)
	}
	cp = turn.Checkpoint
	check(want)
	if _, err := f.store.SupervisorToolFeedback(ctx, stale); err == nil {
		t.Fatal("stale lease read active feedback")
	}
	next := f.attempt
	next.Number, next.TransportAttempt, err = f.store.NextSupervisorModelAttempt(ctx, cp, 0, 0)
	if err != nil || next.Number != 5 || next.TransportAttempt != 2 {
		t.Fatalf("transport after recovery %d/%d: %v", next.Number, next.TransportAttempt, err)
	}
	if _, err := f.store.RecordSupervisorModelStarted(ctx, cp, next); err != nil {
		t.Fatal(err)
	}
	next.Outcome = llm.OutcomeSuccess
	cp, err = f.store.RecordSupervisorModelCompleted(ctx, cp, next, f.response)
	if err != nil {
		t.Fatal(err)
	}
	callID := f.response.ToolCalls[0].ID
	if _, err := f.store.RecordSupervisorToolExecutionStarted(ctx, cp, callID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.store.RecordSupervisorToolResult(ctx, cp, domain.SupervisorToolResult{
		CallID: callID, Status: domain.SupervisorToolCompleted, ResultJSON: "{\"status\":\"completed\"}", CompletedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	check(want)
	again := startToolRepairModel(t, f.store, cp, 0, 1)
	again.Outcome = llm.OutcomeSuccess
	cp, err = f.store.RecordSupervisorToolFeedback(ctx, cp, again, rejectedTestResponse(), "try a different tool")
	if err != nil {
		t.Fatal(err)
	}
	check(domain.SupervisorToolFeedback{ModelAttempt: 6, ToolRound: 1, RejectedRounds: 4, RejectedCalls: 7,
		Consecutive: 1, Reason: "try a different tool"})

	answer := llm.ChatResponse{Text: "One note succeeded. The next batch was rejected."}
	last := startToolRepairModel(t, f.store, cp, 0, 1)
	last.Outcome = llm.OutcomeSuccess
	cp, err = f.store.RecordSupervisorModelCompleted(ctx, cp, last, answer)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := f.store.CompleteSupervisorTurn(ctx, cp, answer, domain.RootAction{
		Version: domain.RootLifecycleVersion, Kind: domain.RootActionContinue, Message: answer.Text,
	}, policy.Decision{Allowed: true}, 0); err != nil {
		t.Fatal(err)
	}
	turn, err = f.store.BeginSupervisorTurn(ctx, replacement.Lease, "new turn")
	if err != nil {
		t.Fatal(err)
	}
	cp = turn.Checkpoint
	check(domain.SupervisorToolFeedback{})
}

func TestSupervisorToolFeedbackAtomicPrivateAndReplayBound(t *testing.T) {
	ctx := t.Context()
	f := newProviderReplayFixture(t)
	f.attempt.SupervisorAttemptID = "" // Legacy starts still require exact feedback replay.
	f.start(t)
	a := f.attempt
	a.Outcome, a.Elapsed = llm.OutcomeSuccess, 7*time.Millisecond
	cp := f.turn.Checkpoint
	response := rejectedTestResponse()
	response.Text = "private-text-sentinel"
	response.Replay = testProviderReplay(t, response.ToolCalls, "private-replay-sentinel")
	reason := "api_key=private-key-sentinel " + strings.Repeat("界", 10000)
	record := func(r llm.ChatResponse, why string) (domain.SupervisorCheckpoint, error) {
		return f.store.RecordSupervisorToolFeedback(ctx, cp, a, r, why)
	}
	bad := response
	bad.ToolRequestRejection = nil
	if _, err := record(bad, reason); apperror.CodeOf(err) != apperror.CodeInvalidArgument {
		t.Fatalf("missing diagnostic accepted: %v", err)
	}
	bad.ToolRequestRejection = llm.NewToolRequestRejection(f.response.ToolCalls, nil)
	if _, err := record(bad, reason); apperror.CodeOf(err) != apperror.CodeInvalidArgument {
		t.Fatalf("foreign diagnostic accepted: %v", err)
	}
	if _, err := f.store.db.Exec("CREATE TRIGGER reject_feedback BEFORE INSERT ON run_supervisor_tool_rejections BEGIN SELECT RAISE(ABORT,'injected'); END;"); err != nil {
		t.Fatal(err)
	}
	if _, err := record(response, reason); err == nil {
		t.Fatal("private diagnostic failure was ignored")
	}
	if after, _, err := f.store.GetSupervisorCheckpoint(ctx, cp.RunID); err != nil || after != cp {
		t.Fatalf("failed transaction changed checkpoint %+v %v", after, err)
	}
	if feedback, err := f.store.SupervisorToolFeedback(ctx, cp); err != nil || feedback != (domain.SupervisorToolFeedback{}) {
		t.Fatalf("failed transaction published feedback %+v %v", feedback, err)
	}
	if _, err := f.store.db.Exec("DROP TRIGGER reject_feedback"); err != nil {
		t.Fatal(err)
	}
	updated, err := record(response, reason)
	if err != nil || updated.TotalTokens != 5 || updated.ExecutionMillis != 7 {
		t.Fatalf("accounted checkpoint %+v %v", updated, err)
	}
	if replay, err := record(response, reason); err != nil || replay != updated {
		t.Fatalf("replay changed usage %+v %v", replay, err)
	}
	if _, err := record(response, "different feedback"); apperror.CodeOf(err) != apperror.CodeConflict {
		t.Fatalf("changed feedback replay: %v", err)
	}
	bad = response
	bad.ToolRequestRejection = llm.NewToolRequestRejection(response.ToolCalls, nil)
	if _, err := record(bad, reason); apperror.CodeOf(err) != apperror.CodeConflict {
		t.Fatalf("changed offered schema replay: %v", err)
	}
	if _, err := f.store.RecordSupervisorModelCompleted(ctx, updated, a, f.response); apperror.CodeOf(err) != apperror.CodeConflict {
		t.Fatalf("feedback replayed as accepted work: %v", err)
	}
	feedback, err := f.store.SupervisorToolFeedback(ctx, updated)
	if err != nil || utf8.RuneCountInString(feedback.Reason) != domain.MaxSupervisorToolFeedbackReasonChars ||
		strings.Contains(feedback.Reason, "private-key-sentinel") {
		t.Fatal("feedback was not bounded and redacted", err)
	}
	history, err := f.store.ListRunEvents(ctx, cp.RunID)
	if err != nil || countRunEventType(history, events.ModelCompletedEvent) != 1 ||
		countRunEventType(history, events.ModelFailedEvent) != 0 || countRunEventType(history, events.ProtocolRepairRequestedEvent) != 0 ||
		countRunEventType(history, events.SupervisorToolBatchEvent) != 0 {
		t.Fatal("unexpected terminal, repair or execution events", err)
	}
	raw, err := json.Marshal(history)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"received-private-id", "pw7", "agent-browser-runtime.v1", "private-key-sentinel", "private-text-sentinel", "private-replay-sentinel"} {
		if strings.Contains(string(raw), private) {
			t.Fatalf("private marker in public history: %s", private)
		}
	}
	for _, table := range []string{"run_supervisor_tool_calls", "run_supervisor_tool_rounds", "run_supervisor_provider_replay", "run_supervisor_assistant_replay"} {
		var count int
		if err := f.store.db.QueryRow("SELECT COUNT(*) FROM "+table+" WHERE run_id=?", cp.RunID).Scan(&count); err != nil || count != 0 {
			t.Fatalf("unexpected %s rows %d %v", table, count, err)
		}
	}
	if usage, err := f.store.GetToolCallUsage(ctx, cp.RunID); err != nil || usage.Consumed != 0 {
		t.Fatalf("feedback charged execution budget %+v %v", usage, err)
	}
	if _, _, _, err := f.store.CompleteSupervisorTurn(ctx, updated, llm.ChatResponse{Text: "done"}, domain.RootAction{
		Version: domain.RootLifecycleVersion, Kind: domain.RootActionContinue, Message: "done",
	}, policy.Decision{Allowed: true}, 0); apperror.CodeOf(err) != apperror.CodeFailedPrecondition {
		t.Fatalf("feedback consumed as a lifecycle action: %v", err)
	}
	hash := strings.Repeat("a", 64)
	err = f.store.RecordProjectHookCall(ctx, updated, llm.ToolCall{Name: "command_runtime"}, domain.ProjectHookCallOrigin{
		TriggerKey: hash, ConfigFingerprint: hash, WorkspaceVersion: hash, Slot: "test", Target: ".",
	})
	if apperror.CodeOf(err) != apperror.CodeFailedPrecondition {
		t.Fatalf("feedback provided project hook authority: %v", err)
	}
}

func TestSupervisorToolFeedbackRespectsPendingRepairAndCancellation(t *testing.T) {
	ctx := t.Context()
	response := rejectedTestResponse()
	for _, toolRepair := range []bool{true, false} {
		st, _, turn, _ := newToolRequestRepairTest(t, toolRepair)
		cp := turn.Checkpoint
		if feedback, err := st.SupervisorToolFeedback(ctx, cp); err != nil || feedback != (domain.SupervisorToolFeedback{}) {
			t.Fatalf("legacy protocol failure became ordinary feedback: %+v %v", feedback, err)
		}
		a := startToolRepairModel(t, st, cp, 1, 0)
		a.Outcome = llm.OutcomeSuccess
		got, err := st.RecordSupervisorToolFeedback(ctx, cp, a, response, "invalid tool version")
		if !toolRepair {
			if apperror.CodeOf(err) != apperror.CodeInvalidArgument {
				t.Fatalf("text-only repair accepted tool feedback: %v", err)
			}
			continue
		}
		if err != nil || got.RepairPhase != domain.ProtocolRepairPending || got.RepairReason != cp.RepairReason {
			t.Fatalf("feedback changed pending repair %+v %v", got, err)
		}
		a = startToolRepairModel(t, st, got, 1, 0)
		a.Outcome = llm.OutcomeSuccess
		if _, err := st.RecordSupervisorModelCompleted(ctx, got, a, llm.ChatResponse{Text: "done"}); err == nil {
			t.Fatal("feedback satisfied the legacy requirement for an actual tool result")
		}
		if _, err := application.NewRunService(st).Cancel(ctx, got.RunID); err != nil {
			t.Fatal(err)
		}
		if _, err := st.RecordSupervisorToolFeedback(ctx, got, a, response, "late feedback"); err == nil {
			t.Fatal("cancelled run accepted more feedback")
		}
	}
}

func TestSupervisorToolFeedbackSettlesOneModelReservation(t *testing.T) {
	ctx := t.Context()
	st, run, lease := newMonetarySupervisor(t)
	turn, err := st.BeginSupervisorTurn(ctx, lease, "model cost on rejection")
	if err != nil {
		t.Fatal(err)
	}
	cp := turn.Checkpoint
	a := llm.ModelAttempt{SupervisorAttemptID: cp.AttemptID, Number: 1, MaxAttempts: 1, Provider: "mock", Model: "mock-code"}
	reserveSupervisorMoney(t, st, run.ID, a, 1000)
	if _, err := st.RecordSupervisorModelStarted(ctx, cp, a); err != nil {
		t.Fatal(err)
	}
	a.Outcome = llm.OutcomeSuccess
	for i := 0; i < 2; i++ {
		if _, err := st.RecordSupervisorToolFeedback(ctx, cp, a, rejectedTestResponse(), "invalid tool version"); err != nil {
			t.Fatal(err)
		}
		usage, err := st.GetMonetaryUsage(ctx, run.ID)
		if err != nil || usage.SettledMicros != 8 || usage.ReleasedMicros != 992 {
			t.Fatalf("model usage on replay %d: %+v %v", i, usage, err)
		}
	}
}

func TestSupervisorToolFeedbackLegacyRepairBoundary(t *testing.T) {
	for _, test := range []struct {
		name              string
		native, primary   int
		missingDiagnostic bool
	}{
		{name: "all rejected"},
		{name: "earlier native round", native: 1, primary: 1},
		{name: "feedback only before repair", primary: domain.MaxSupervisorToolRounds},
		{name: "missing private binding", missingDiagnostic: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx := t.Context()
			f := newProviderReplayFixture(t)
			cp := f.turn.Checkpoint
			var err error
			if test.native > 0 {
				f.start(t)
				f.attempt.Outcome = llm.OutcomeSuccess
				cp, err = f.store.RecordSupervisorModelCompleted(ctx, cp, f.attempt, f.response)
				if err != nil {
					t.Fatal(err)
				}
				id := f.response.ToolCalls[0].ID
				if _, err := f.store.RecordSupervisorToolExecutionStarted(ctx, cp, id); err != nil {
					t.Fatal(err)
				}
				if _, _, err := f.store.RecordSupervisorToolResult(ctx, cp, domain.SupervisorToolResult{CallID: id, Status: domain.SupervisorToolCompleted, ResultJSON: `{"status":"completed"}`, CompletedAt: time.Now().UTC()}); err != nil {
					t.Fatal(err)
				}
			}
			action := domain.RootAction{Version: domain.RootLifecycleVersion, Kind: domain.RootActionWait, Message: "The requested tool batch was not executed.", Reason: "Need the correct input path."}
			raw, err := json.Marshal(action)
			if err != nil {
				t.Fatal(err)
			}
			answer := llm.ChatResponse{Text: string(raw), Usage: llm.Usage{InputTokens: 1, OutputTokens: 1, TotalTokens: 2}}
			proposal := rejectedTestResponse()
			reject := func(repair int, checkEarly bool) {
				t.Helper()
				a := startToolRepairModel(t, f.store, cp, repair, test.native)
				a.Outcome = llm.OutcomeSuccess
				if checkEarly {
					if _, err := f.store.RecordSupervisorModelCompleted(ctx, cp, a, answer); apperror.CodeOf(err) != apperror.CodeInvalidArgument {
						t.Fatalf("closed before the boundary: %v", err)
					}
				}
				cp, err = f.store.RecordSupervisorToolFeedback(ctx, cp, a, proposal, "invalid tool version")
				if err != nil {
					t.Fatal(err)
				}
			}
			for range test.primary {
				reject(0, false)
			}
			a := startToolRepairModel(t, f.store, cp, 0, test.native)
			reason, err := domain.NewSupervisorToolRequestRepairReason(test.native, "invalid tool version")
			if err != nil {
				t.Fatal(err)
			}
			cp, err = f.store.RecordSupervisorProtocolFailure(ctx, cp, a, proposal, reason, true)
			if err != nil {
				t.Fatal(err)
			}
			remaining := domain.MaxSupervisorToolRounds - test.native - test.primary
			for i := range remaining {
				reject(1, i == remaining-1)
			}
			if _, _, _, err := f.store.CompleteSupervisorTurn(ctx, cp, answer, action, policy.Decision{Allowed: true}, 0); err == nil {
				t.Fatal("rejection became a lifecycle decision")
			}
			if test.missingDiagnostic {
				if _, err := f.store.db.ExecContext(ctx, `DELETE FROM run_supervisor_tool_rejections WHERE run_id=? AND model_attempt=?`, cp.RunID, a.Number+remaining); err != nil {
					t.Fatal(err)
				}
			}
			if err := f.store.Close(); err != nil {
				t.Fatal(err)
			}
			f.store, err = Open(f.path)
			if err != nil {
				t.Fatal(err)
			}
			expireTestRunExecutionLease(t, ctx, f.store, f.lease)
			replacement, err := f.store.AcquireRunExecutionLease(ctx, domain.AcquireRunExecutionLeaseRequest{RunID: cp.RunID, OwnerID: "feedback-boundary", TTL: time.Minute})
			if err != nil {
				t.Fatal(err)
			}
			turn, err := f.store.BeginSupervisorTurn(ctx, replacement.Lease, cp.PendingInput)
			if err != nil || !turn.Recovered || turn.Checkpoint.RepairPhase != domain.ProtocolRepairPending || turn.Checkpoint.RepairReason != reason {
				t.Fatalf("lost pending repair: %+v %v", turn.Checkpoint, err)
			}
			cp = turn.Checkpoint
			final := startToolRepairModel(t, f.store, cp, 1, test.native)
			final.Outcome = llm.OutcomeSuccess
			updated, err := f.store.RecordSupervisorModelCompleted(ctx, cp, final, answer)
			if remaining == 0 || test.missingDiagnostic {
				if apperror.CodeOf(err) != apperror.CodeInvalidArgument {
					t.Fatalf("unbound repair allowed: %v", err)
				}
				return
			}
			if err != nil || updated.RepairPhase != domain.ProtocolRepairPending {
				t.Fatalf("fresh boundary response %+v %v", updated, err)
			}
			if replay, err := f.store.RecordSupervisorModelCompleted(ctx, cp, final, answer); err != nil || replay != updated {
				t.Fatalf("replay changed state: %+v %v", replay, err)
			}
			_, settled, _, err := f.store.CompleteSupervisorTurn(ctx, updated, answer, action, policy.Decision{Allowed: true}, 0)
			if err != nil || settled.RepairPhase != domain.ProtocolRepairNone || settled.RepairReason != "" {
				t.Fatalf("repair not settled: %+v %v", settled, err)
			}
			history, err := f.store.ListRunEvents(ctx, cp.RunID)
			if err != nil || countRunEventType(history, events.ProtocolRepairRequestedEvent) != 1 || countRunEventType(history, events.ProtocolRepairStartedEvent) != 1 || countRunEventType(history, events.ProtocolRepairCompletedEvent) != 1 || countRunEventType(history, events.SupervisorToolBatchEvent) != test.native {
				t.Fatalf("unexpected repair or tool events: %v", err)
			}
		})
	}
}
