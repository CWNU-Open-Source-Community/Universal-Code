package store

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/pricing"
)

func startSpecialistFeedbackModel(t *testing.T, st *SQLiteStore, ref domain.AgentAttemptRef, round, wantTransport int) llm.ModelAttempt {
	t.Helper()
	n, transport, _, err := st.NextSpecialistModelAttempt(t.Context(), ref, 0)
	if err != nil || transport != wantTransport {
		t.Fatalf("next model %d transport %d, want %d: %v", n, transport, wantTransport, err)
	}
	m := llm.ModelAttempt{Number: n, TransportAttempt: transport, MaxAttempts: 2, ToolRound: round, Provider: "mock", Model: "mock-code"}
	if started, err := st.RecordSpecialistModelStarted(t.Context(), ref, m); err != nil || !started {
		t.Fatalf("start model %d: started=%v err=%v", n, started, err)
	}
	m.Outcome = llm.OutcomeSuccess
	return m
}

func TestSpecialistToolFeedbackTransportReopenAndLifecycle(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "feedback.db")
	st := openCurrentTestDatabase(t, path)
	run, child, _, binding, _ := boundWorkerFixture(t, st, nil)
	ref := binding.Ref
	if got, err := st.SpecialistToolFeedback(ctx, ref); err != nil || got != (domain.SupervisorToolFeedback{}) {
		t.Fatalf("unexpected initial feedback %+v %v", got, err)
	}
	m := startSpecialistFeedbackModel(t, st, ref, 0, 1)
	m.Outcome, m.FailureReason, m.ErrorText = llm.OutcomePermanent, llm.ProviderFailureContextLimit, "context limit"
	if _, err := st.RecordSpecialistModelFailed(ctx, ref, m, nil); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.ClaimSpecialistContextRecovery(ctx, ref, m, 1000); err != nil || !ok {
		t.Fatalf("context recovery %v %v", ok, err)
	}
	m = startSpecialistFeedbackModel(t, st, ref, 0, 1)
	m.Outcome, m.ErrorText, m.RetryPlanned, m.Elapsed = llm.OutcomeRetryable, "temporary reset", true, time.Millisecond
	if _, err := st.RecordSpecialistModelFailed(ctx, ref, m, nil); err != nil {
		t.Fatal(err)
	}

	const reason = "invalid tool version"
	response := rejectedTestResponse()
	for i := 0; i < 6; i++ {
		transport := 1
		if i == 0 {
			transport = 2
		}
		m = startSpecialistFeedbackModel(t, st, ref, 0, transport)
		charged, err := st.RecordSpecialistToolFeedback(ctx, ref, m, response, reason)
		if err != nil || charged.Usage.TotalTokens != 5*int64(i+1) || charged.Usage.ExecutionMillis != 1 {
			t.Fatalf("rejection %d usage %+v %v", i+1, charged.Usage, err)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	want := domain.SupervisorToolFeedback{ModelAttempt: 8, RejectedRounds: 6, RejectedCalls: 6, Consecutive: 6, Reason: reason}
	if got, err := st.SpecialistToolFeedback(ctx, ref); err != nil || got != want {
		t.Fatalf("feedback after reopen %+v %v", got, err)
	}
	if _, _, err := st.ContinueSpecialistAttempt(ctx, ref, "continue-from-rejection"); err == nil {
		t.Fatal("rejection was accepted as a lifecycle action")
	}
	if got, err := st.ListSessionMessages(ctx, child.SessionID, true); err != nil || len(got) != 0 {
		t.Fatalf("messages %d %v", len(got), err)
	}
	if got, err := st.ListSpecialistToolRounds(ctx, ref); err != nil || len(got) != 0 {
		t.Fatalf("tool rounds %d %v", len(got), err)
	}
	if got, err := st.GetToolCallUsage(ctx, run.ID); err != nil || got.Consumed != 0 {
		t.Fatalf("tool budget %+v %v", got, err)
	}

	decision := policy.Decision{Allowed: true, Risk: "low", Reason: "allowed"}
	m = startSpecialistFeedbackModel(t, st, ref, 0, 1)
	valid := llm.ChatResponse{ToolCalls: []llm.ToolCall{{ID: "safe", Name: "workspace_read", Arguments: json.RawMessage(`{"version":"agent-code-tools.v1","path":"proof.txt","start_line":1,"end_line":2}`)}}, Usage: response.Usage}
	if _, err := st.RecordSpecialistToolModelCompleted(ctx, ref, m, valid, "worker input", decision); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := st.db.QueryRowContext(ctx, `SELECT json_extract(payload_json,'$.tool_call_count') FROM run_events
		WHERE run_id=? AND source='specialist_model_gateway' AND type='model.completed' AND subject_id=?`,
		run.ID, specialistModelSubject(ref.AttemptID, m.Number)).Scan(&count); err != nil || count != 1 {
		t.Fatalf("accepted model receipt lost its tool cost: count=%d err=%v", count, err)
	}
	if _, _, _, err := st.NextSpecialistModelAttempt(ctx, ref, 0); err == nil {
		t.Fatal("pending tool call bypassed")
	}
	c, err := st.GetSpecialistToolCall(ctx, ref, "safe")
	if err != nil {
		t.Fatal(err)
	}
	c.Status, c.ResultJSON = domain.SupervisorToolCompleted, `{"status":"completed"}`
	if err := st.CompleteSpecialistToolCall(ctx, c); err != nil {
		t.Fatal(err)
	}

	m = startSpecialistFeedbackModel(t, st, ref, 1, 1)
	if _, err := st.RecordSpecialistToolFeedback(ctx, ref, m, response, reason); err != nil {
		t.Fatal(err)
	}
	want = domain.SupervisorToolFeedback{ModelAttempt: 10, ToolRound: 1, RejectedRounds: 7, RejectedCalls: 7, Consecutive: 1, Reason: reason}
	if got, err := st.SpecialistToolFeedback(ctx, ref); err != nil || got != want {
		t.Fatalf("later feedback %+v %v", got, err)
	}
	m = startSpecialistFeedbackModel(t, st, ref, 1, 1)
	action := domain.SpecialistAction{Version: domain.SpecialistLifecycleVersion, Kind: domain.SpecialistActionContinue, Message: "continue after tool result"}
	result := llm.ChatResponse{Text: specialistActionResponse(t, action), Usage: response.Usage}
	if _, err := st.RecordSpecialistModelCompleted(ctx, ref, m, result, "assigned review", action, decision); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := st.NextSpecialistModelAttempt(ctx, ref, 0); err == nil {
		t.Fatal("started a model after accepting a lifecycle action")
	}
	if _, _, err := st.ContinueSpecialistAttempt(ctx, ref, "continue-after-result"); err != nil {
		t.Fatal(err)
	}
}

func TestSpecialistToolFeedbackAtomicPrivateReplayAndCost(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "feedback-cost.db")
	st := openCurrentTestDatabase(t, path)
	run, _, _, binding, _ := boundWorkerFixture(t, st, nil)
	ref := binding.Ref
	prices := monetaryTestSnapshot(t, time.Now().UTC())
	prices.Entries[0].ToolCallMicros = 7
	prices.Fingerprint = pricing.Fingerprint(prices)
	if _, _, err := st.ImportPriceSnapshot(ctx, prices); err != nil {
		t.Fatal(err)
	}
	model := llm.ModelAttempt{SpecialistAttemptID: ref.AttemptID, Number: 1, TransportAttempt: 1, MaxAttempts: 2, Provider: "mock", Model: "mock-code",
		Context: &llm.ModelContextAudit{TokenBudget: 1, EstimatedTokens: 1, Included: []llm.ModelContextSource{{Kind: "specialist_task_brief", SourceID: binding.BriefFingerprint, Tokens: 1}}}}
	if _, err := st.RecordSpecialistModelStarted(ctx, ref, model); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.ReserveModelCost(ctx, domain.MonetaryReserveRequest{RunID: run.ID, Scope: domain.MonetaryScopeSpecialist, Provider: model.Provider, Model: model.Model,
		AttemptNumber: model.MonetaryAttemptNumber(), ReservedMicros: 100, PriceFingerprint: prices.Fingerprint, EstimateSource: "feedback-test"}); err != nil {
		t.Fatal(err)
	}
	model.Outcome = llm.OutcomeSuccess
	response := rejectedTestResponse()
	response.Text = "private-text-sentinel"
	response.Replay = testProviderReplay(t, response.ToolCalls, "private-replay-sentinel")
	reason := "api_key=private-key-sentinel " + strings.Repeat("界", 3000)
	before, err := st.ListRunEvents(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.db.Exec(`CREATE TRIGGER fail_feedback BEFORE INSERT ON specialist_tool_feedback BEGIN SELECT RAISE(ABORT,'injected'); END;`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.RecordSpecialistToolFeedback(ctx, ref, model, response, reason); err == nil || !strings.Contains(err.Error(), "injected") {
		t.Fatalf("expected diagnostic write failure, got %v", err)
	}
	if got, ok, err := st.GetAgentAttempt(ctx, ref.AttemptID); err != nil || !ok || got.UsageRecordedAt != nil {
		t.Fatalf("partial charge %+v %v", got.Usage, err)
	}
	if events, err := st.ListRunEvents(ctx, run.ID); err != nil || len(events) != len(before) {
		t.Fatalf("partial events %d %v", len(events), err)
	}
	if _, err := st.db.Exec(`DROP TRIGGER fail_feedback`); err != nil {
		t.Fatal(err)
	}
	bad := response
	bad.ToolRequestRejection = nil
	if _, err := st.RecordSpecialistToolFeedback(ctx, ref, model, bad, reason); err == nil {
		t.Fatal("accepted missing diagnostic")
	}
	for i := 0; i < 2; i++ {
		got, err := st.RecordSpecialistToolFeedback(ctx, ref, model, response, reason)
		if err != nil || got.Usage.TotalTokens != 5 {
			t.Fatalf("feedback %d: %+v %v", i, got.Usage, err)
		}
	}
	feedback, err := st.SpecialistToolFeedback(ctx, ref)
	if err != nil || feedback.RejectedCalls != 1 || utf8.RuneCountInString(feedback.Reason) != domain.MaxSupervisorToolFeedbackReasonChars {
		t.Fatalf("feedback %+v %v", feedback, err)
	}
	var diagnostic string
	if err := st.db.QueryRowContext(ctx, `SELECT diagnostic_json FROM specialist_tool_feedback WHERE agent_attempt_id=?`, ref.AttemptID).Scan(&diagnostic); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(diagnostic, "pw7") || strings.Contains(diagnostic, "received-private-id") || !strings.Contains(diagnostic, "browser_snapshot.v2") {
		t.Fatal("unsafe or incomplete private diagnostic")
	}
	bad.ToolRequestRejection = llm.NewToolRequestRejection(response.ToolCalls, nil)
	if _, err := st.RecordSpecialistToolFeedback(ctx, ref, model, bad, reason); apperror.CodeOf(err) != apperror.CodeConflict {
		t.Fatalf("diagnostic drift: %v", err)
	}
	model.Outcome, model.ErrorText = llm.OutcomeInvalidResponse, feedback.Reason
	if _, err := st.RecordSpecialistModelFailed(ctx, ref, model, &response.Usage); apperror.CodeOf(err) != apperror.CodeConflict {
		t.Fatalf("replay lost tool rejection: %v", err)
	}
	events, err := st.ListRunEvents(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(events)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"received-private-id", "pw7", "agent-browser-runtime.v1", "private-key-sentinel", "private-text-sentinel", "private-replay-sentinel"} {
		if strings.Contains(string(raw), private) {
			t.Fatalf("private marker in event history: %s", private)
		}
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	if usage, err := reopened.GetMonetaryUsage(ctx, run.ID); err != nil || usage.SettledMicros != 15 || usage.ReleasedMicros != 85 {
		t.Fatalf("feedback price %+v %v", usage, err)
	}
	late := startSpecialistFeedbackModel(t, reopened, ref, 0, 1)
	if _, err := application.NewRunService(reopened).Cancel(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := reopened.RecordSpecialistToolFeedback(ctx, ref, late, response, reason); err == nil {
		t.Fatal("accepted feedback after cancellation")
	}
}

func TestSpecialistToolFeedbackOnlyClassifiesBatchAndArgumentErrors(t *testing.T) {
	ctx := t.Context()
	st := openWorkItemTestStore(t)
	_, _, _, binding, _ := boundWorkerFixture(t, st, &domain.WorkerProfile{Tools: []string{"command_runtime"}})
	model := startSpecialistFeedbackModel(t, st, binding.Ref, 0, 1)
	valid := llm.ToolCall{ID: "call", Name: "command_runtime", Arguments: json.RawMessage(`{"version":"command-runtime.v2","action":"list"}`)}
	complete := func(calls ...llm.ToolCall) error {
		_, err := st.RecordSpecialistToolModelCompleted(ctx, binding.Ref, model, llm.ChatResponse{ToolCalls: calls}, "input", policy.Decision{Allowed: true, Reason: "allowed", Risk: "low"})
		return err
	}
	var rejection *domain.SpecialistToolRejection
	if err := complete(valid, valid); !errors.As(err, &rejection) || rejection.Index != -1 {
		t.Fatalf("duplicate ID: %v", err)
	}
	bad := llm.ToolCall{ID: "another", Name: valid.Name, Arguments: json.RawMessage(`{}`)}
	if err := complete(valid, bad); !errors.As(err, &rejection) || rejection.Index != 1 {
		t.Fatalf("invalid arguments: %v", err)
	}
	bad.Name = "workspace_read"
	if err := complete(bad); apperror.CodeOf(err) != apperror.CodePolicyDenied || errors.As(err, &rejection) {
		t.Fatalf("denied by worker profile: %v", err)
	}
	if err := complete(); err == nil || errors.As(err, &rejection) {
		t.Fatalf("empty batch: %v", err)
	}
	unbound, _, ref, m, _ := newSpecialistMonetaryLedger(t)
	m.Outcome = llm.OutcomeSuccess
	if _, err := unbound.RecordSpecialistToolFeedback(ctx, ref, m, rejectedTestResponse(), "invalid request"); apperror.CodeOf(err) != apperror.CodeFailedPrecondition {
		t.Fatalf("unbound specialist: %v", err)
	}
}

func TestSchemaV243PreservesSpecialistFailuresWithoutFeedback(t *testing.T) {
	ctx := t.Context()
	seed := openWorkItemTestStore(t)
	_, _, _, binding, _ := boundWorkerFixture(t, seed, nil)
	ref := binding.Ref
	model := startSpecialistFeedbackModel(t, seed, ref, 0, 1)
	model.Outcome, model.ErrorText = llm.OutcomeInvalidResponse, "ordinary legacy failure"
	response := rejectedTestResponse()
	if _, err := seed.RecordSpecialistModelFailed(ctx, ref, model, &response.Usage); err != nil {
		t.Fatal(err)
	}
	st := historicalTestDatabaseFromSeed(t, seed, filepath.Join(t.TempDir(), "v242.db"), 242)
	calls, events := legacyFixtureRows(t, st, "specialist_model_calls"), legacyFixtureRows(t, st, "run_events")
	if err := st.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	assertNoForeignKeyViolations(t, st.db)
	assertLatestMigrationLedger(t, st, migrationPlan())
	if !reflect.DeepEqual(calls, legacyFixtureRows(t, st, "specialist_model_calls")) || !reflect.DeepEqual(events, legacyFixtureRows(t, st, "run_events")) {
		t.Fatal("v243 rewrote model or event history")
	}
	diagnostic := response.ToolRequestRejection
	if _, err := st.db.Exec(`INSERT INTO specialist_tool_feedback(agent_attempt_id,model_attempt,diagnostic_json,diagnostic_sha256) VALUES (?,1,?,?)`, ref.AttemptID, string(diagnostic.DiagnosticJSON()), diagnostic.DiagnosticSHA256()); err == nil {
		t.Fatal("ordinary failure relabeled as feedback")
	}
	if got, err := st.SpecialistToolFeedback(ctx, ref); err != nil || got != (domain.SupervisorToolFeedback{}) {
		t.Fatalf("legacy failure counted as feedback %+v %v", got, err)
	}
	model = startSpecialistFeedbackModel(t, st, ref, 0, 2)
	if _, err := st.RecordSpecialistToolFeedback(ctx, ref, model, response, "invalid version"); err != nil {
		t.Fatal(err)
	}
	if n, tr, _, err := st.NextSpecialistModelAttempt(ctx, ref, 0); err != nil || n != 3 || tr != 1 {
		t.Fatalf("migrated feedback: next=%d transport=%d %v", n, tr, err)
	}
	older := openHistoricalTestDatabase(t, filepath.Join(t.TempDir(), "older.db"), 242)
	if err := copyHistoricalFixtureData(ctx, st, older); err == nil || !strings.Contains(err.Error(), "specialist_tool_feedback") {
		t.Fatalf("v242 fixture discarded private feedback: %v", err)
	}
}
