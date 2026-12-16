package application_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

// Inspect what the provider actually sees. A schema description, metadata or
// an internal event alone cannot tell the model that its batch did not run.
func requireToolFeedback(t *testing.T, req llm.ChatRequest, facts ...string) {
	t.Helper()
	if req.Metadata["protocol_repair"] != "" {
		t.Fatal("ordinary tool feedback used the protocol repair allowance")
	}
	requireUnexecutedBatchObservation(t, req, facts...)
}

func requireUnexecutedBatchObservation(t *testing.T, req llm.ChatRequest, facts ...string) {
	t.Helper()
	var reason string
	for _, msg := range req.Messages {
		for line := range strings.SplitSeq(msg.Content, "\n") {
			if !strings.Contains(line, `"tool_feedback"`) {
				continue
			}
			var observation struct {
				Feedback struct {
					Status string `json:"status"`
					Reason string `json:"reason"`
				} `json:"tool_feedback"`
			}
			if err := json.Unmarshal([]byte(line), &observation); err != nil || observation.Feedback.Status != "not_executed" {
				t.Fatalf("invalid model feedback: status=%q err=%v", observation.Feedback.Status, err)
			}
			if reason != "" {
				t.Fatal("the model received more than one pending feedback record")
			}
			reason = observation.Feedback.Reason
		}
	}
	if reason == "" || utf8.RuneCountInString(reason) > domain.MaxSupervisorToolFeedbackReasonChars {
		t.Fatalf("missing or oversized rejection reason: bytes=%d", len(reason))
	}
	for _, fact := range facts {
		if !strings.Contains(reason, fact) {
			t.Fatalf("feedback omitted %q", fact)
		}
	}
}

func assertNoRejectedToolInput(t *testing.T, st *store.SQLiteStore, run domain.Run, requests []llm.ChatRequest, markers ...string) {
	t.Helper()
	history, err := st.ListSessionMessages(t.Context(), run.SessionID, true)
	if err != nil {
		t.Fatal(err)
	}
	log, err := st.ListRunEvents(t.Context(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	rounds, err := st.ListRunSupervisorToolRoundsPage(t.Context(), run.ID, 0, 10)
	if err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]any{"requests": requests, "history": history, "events": log, "rounds": rounds} {
		raw, err := json.Marshal(data)
		if err != nil {
			t.Fatal(err)
		}
		for _, marker := range markers {
			if bytes.Contains(raw, []byte(marker)) {
				t.Fatalf("rejected input leaked into %s", name)
			}
		}
	}
}

func TestThreadToolFeedbackAllowsHonestReplyWithoutClaimingExecution(t *testing.T) {
	for _, rejected := range []int{1, domain.MaxSupervisorToolRounds} {
		t.Run(fmt.Sprintf("rejected_%d", rejected), func(t *testing.T) {
			const message = "No note was saved. The request was rejected."
			provider := &scriptedToolProvider{}
			for i := range rejected {
				provider.responses = append(provider.responses, toolResponse(fmt.Sprintf("bad-note-%d", i), "note_create", `{"title":123}`))
			}
			provider.responses = append(provider.responses, textResponse(rootActionResponse(domain.RootActionFinish, message, "No changes", "")))
			st, turns, request := threadControlFixture(t, provider)
			result, err := turns.Execute(t.Context(), request)
			requests := provider.Requests()
			if err != nil || result.Execution == nil || len(requests) != rejected+1 || result.ToolCalled ||
				result.Submission.Message.Status != domain.OperatorSteeringCommitted {
				t.Fatalf("reply after rejection: calls=%d toolCalled=%t err=%v", len(requests), result.ToolCalled, err)
			}
			for i, req := range requests {
				if i > 0 {
					requireToolFeedback(t, req, "note_create")
				}
				if i == domain.MaxSupervisorToolRounds {
					if len(req.Tools) != 0 {
						t.Fatal("all-rejected segment did not withdraw its tools at the scheduling boundary")
					}
				} else if !hasToolSpec(req, "note_create") {
					t.Fatalf("tool was withdrawn early after %d rejections", i)
				}
			}
			steps := result.Execution.Execution.Steps
			if len(steps) != 1 || steps[0].Text != message || steps[0].ToolCalls != 0 || steps[0].RunStatus != domain.RunRunning {
				t.Fatal("explaining a rejection should leave the Run open without a completed tool")
			}
			list, err := st.ListRunEvents(t.Context(), result.Submission.Run.ID)
			if err != nil {
				t.Fatal(err)
			}
			for _, kind := range []string{events.NoteCreatedEvent, events.SupervisorToolBatchEvent,
				events.ProtocolRepairRequestedEvent, events.SupervisorRunCompletedEvent, events.ThreadTurnFailedEvent} {
				if countEventType(list, kind) != 0 {
					t.Fatalf("reply after no execution emitted %s", kind)
				}
			}
			assertOneBoundaryTranscriptInput(t, st, request.ThreadID, request.Content)
		})
	}
}

func TestThreadToolFeedbackChargesModelBudgetBeforeAnotherDecision(t *testing.T) {
	st, run, _, input := toolBoundaryFixture(t, domain.Budget{MaxTurns: 4, MaxTokens: 8, MaxToolCalls: 3})
	provider := &scriptedToolProvider{responses: []*llm.ChatResponse{
		toolResponse("first", "run_code", `{"code":false}`),
		toolResponse("second", "run_code", `{"code":12}`),
		boundaryRead("over-budget", 1),
	}}
	turns := toolBoundaryService(st, st, provider)
	_, err := turns.Execute(t.Context(), input)
	var failed *application.ThreadTurnFailedError
	requests := provider.Requests()
	if !errors.As(err, &failed) || apperror.CodeOf(err) != apperror.CodeResourceExhausted || len(requests) != 2 {
		t.Fatalf("expected token exhaustion after two model decisions: calls=%d err=%v", len(requests), err)
	}
	requireToolFeedback(t, requests[1], "run_code")
	cp, found, err := st.GetSupervisorCheckpoint(t.Context(), run.ID)
	if err != nil || !found || cp.TotalTokens != 8 || cp.Phase != domain.SupervisorIdle || requests[1].MaxTokens != 4 {
		t.Fatalf("model budget or turn closure lost: checkpoint=%+v maxTokens=%d err=%v", cp, requests[1].MaxTokens, err)
	}
	usage, err := st.GetToolCallUsage(t.Context(), run.ID)
	if err != nil || usage.Consumed != 0 {
		t.Fatalf("unexecuted calls consumed tool budget: %+v err=%v", usage, err)
	}
	if _, err := turns.Execute(t.Context(), input); !errors.As(err, &failed) || len(provider.Requests()) != 2 {
		t.Fatalf("replay retried a budget-exhausted turn: %v", err)
	}
}
