package application_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

// Simulate the host going away after accounting the rejected request but
// before sending a follow-up. The next runner must use only durable data.
type interruptAfterToolFeedback struct {
	*store.SQLiteStore
	cancel context.CancelFunc
}

func (s interruptAfterToolFeedback) RecordSupervisorToolFeedback(ctx context.Context, cp domain.SupervisorCheckpoint, attempt llm.ModelAttempt, response llm.ChatResponse, reason string) (domain.SupervisorCheckpoint, error) {
	updated, err := s.SQLiteStore.RecordSupervisorToolFeedback(ctx, cp, attempt, response, reason)
	if err == nil && attempt.Number == 3 {
		s.cancel()
	}
	return updated, err
}

func TestToolFeedbackSurvivesRestartWithoutReplayingEarlierAction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "feedback.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	provider := &scriptedToolProvider{responses: []*llm.ChatResponse{
		toolResponse("before", "note_create", `{"title":"First","content":"saved before rejection"}`),
		toolResponse("bad-1", "note_create", `{"title":73,"content":"no-echo-bad-1"}`),
		toolResponse("bad-2", "note_create", `{"title":74,"content":"no-echo-bad-2"}`),
	}}
	run := newStartedRunForProvider(t, db, provider.Name(), domain.Budget{MaxTurns: 3, MaxToolCalls: 2})
	before, stepErr := newToolLoopSupervisor(interruptAfterToolFeedback{db, cancel}, provider).StepWithInput(ctx, run.ID, "Keep the first note, then add the second.")
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if stepErr == nil || ctx.Err() == nil || len(provider.Requests()) != 3 || before.Checkpoint.TotalTokens != 12 || before.Checkpoint.Phase != domain.SupervisorTurnStarted {
		t.Fatalf("unexpected interrupted state: calls=%d tokens=%d phase=%s err=%v", len(provider.Requests()), before.Checkpoint.TotalTokens, before.Checkpoint.Phase, stepErr)
	}
	reopened, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	next := &scriptedToolProvider{responses: []*llm.ChatResponse{
		toolResponse("after", "note_create", `{"title":"Second","content":"saved after restart"}`),
		textResponse(rootActionResponse(domain.RootActionContinue, "Both notes saved.", "", "")),
	}}
	after, err := newToolLoopSupervisor(reopened, next).Step(t.Context(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	requests := next.Requests()
	if len(requests) != 2 || !after.Recovered || after.ModelAttempts != 5 || after.ProtocolRepairs != 0 || after.ToolCalls != 2 || after.Checkpoint.TotalTokens != 20 || before.AttemptID != after.AttemptID {
		t.Fatalf("resume changed accounting: calls=%d recovered=%t attempts=%d tools=%d tokens=%d", len(requests), after.Recovered, after.ModelAttempts, after.ToolCalls, after.Checkpoint.TotalTokens)
	}
	requireToolFeedback(t, requests[0], "note_create")
	rejectionsRestored := false
	for _, m := range requests[0].Messages {
		rejectionsRestored = rejectionsRestored || strings.Contains(m.Content, `"consecutive":2`)
	}
	if !rejectionsRestored {
		t.Fatal("lost rejection count after restart")
	}
	if !hasToolResults(requests[0]) {
		t.Fatal("lost verified effects after reopening")
	}
	for _, m := range requests[1].Messages {
		if strings.Contains(m.Content, `"tool_feedback"`) {
			t.Fatal("stale rejection survived a completed round")
		}
	}
	notes, err := reopened.ListNotes(t.Context(), domain.NoteFilter{RunID: run.ID})
	if err != nil || len(notes) != 2 || notes[0].Title == notes[1].Title {
		t.Fatalf("notes repeated or lost: %d %v", len(notes), err)
	}
	log, err := reopened.ListRunEvents(t.Context(), run.ID)
	if err != nil || countEventType(log, events.ModelStartedEvent) != 5 || countEventType(log, events.AgentTurnFailedEvent) != 0 || countEventType(log, events.SupervisorToolBatchEvent) != 2 {
		t.Fatalf("duplicate execution or false failure: %v", err)
	}
	assertNoRejectedToolInput(t, reopened, run, requests, "no-echo-bad-1", "no-echo-bad-2")
}

func TestToolFeedbackLegacyCorrectionReachesHonestBoundaryAfterRestart(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "older-requests.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	provider := &scriptedToolProvider{}
	run := newStartedRunForProvider(t, db, provider.Name(), domain.Budget{MaxTurns: 3, MaxToolCalls: 3})
	turn, err := db.BeginSupervisorTurn(ctx, acquireTestRunExecutionLease(t, ctx, db, run.ID), "Save the note after checking which title I want.")
	if err != nil {
		t.Fatal(err)
	}
	attempt := llm.ModelAttempt{Number: 1, TransportAttempt: 1, MaxAttempts: 3, Provider: provider.Name(), Model: "model"}
	if inserted, err := db.RecordSupervisorModelStarted(ctx, turn.Checkpoint, attempt); err != nil || !inserted {
		t.Fatalf("original request: %v", err)
	}
	reason, err := domain.NewSupervisorToolRequestRepairReason(0, "invalid note title")
	if err != nil {
		t.Fatal(err)
	}
	original := toolResponse("original-invalid", "note_create", `{"title":42}`)
	if _, err = db.RecordSupervisorProtocolFailure(ctx, turn.Checkpoint, attempt, *original, reason, true); err != nil {
		t.Fatal(err)
	}
	releaseTestRunExecutionLease(t, ctx, db, run.ID)
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	for range domain.MaxSupervisorToolRounds {
		provider.responses = append(provider.responses, toolResponse("bad-title", "note_create", `{"title":true}`))
	}
	provider.responses = append(provider.responses, textResponse(rootActionResponse(domain.RootActionWait, "Which title should I use?", "", "A note title is required.")))
	result, err := newToolLoopSupervisor(reopened, provider).Step(ctx, run.ID)
	reqs := provider.Requests()
	if err != nil || !result.Recovered || result.ProtocolRepairs != 1 || result.ToolCalls != 0 || len(reqs) != domain.MaxSupervisorToolRounds+1 || len(reqs[len(reqs)-1].Tools) != 0 || result.Action.Kind != domain.RootActionWait {
		t.Fatalf("legacy correction: recovered=%t repairs=%d tools=%d requests=%d status=%s err=%v", result.Recovered, result.ProtocolRepairs, result.ToolCalls, len(reqs), result.RunStatus, err)
	}
	requireUnexecutedBatchObservation(t, reqs[len(reqs)-1], "note_create")
	log, err := reopened.ListRunEvents(ctx, run.ID)
	if err != nil || countEventType(log, events.ProtocolRepairRequestedEvent) != 1 || countEventType(log, events.ProtocolRepairStartedEvent) != 1 || countEventType(log, events.NoteCreatedEvent) != 0 {
		t.Fatalf("legacy repair produced duplicate events or an effect: %v", err)
	}
}
