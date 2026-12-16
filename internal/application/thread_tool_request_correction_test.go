package application_test

import (
	"encoding/json"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

func TestThreadToolFeedbackRejectsWholeBatchAndContinuesActualResults(t *testing.T) {
	// One invalid member rejects the entire batch, including its valid member.
	bad := toolBatchResponse(
		llm.ToolCall{ID: "not-executed", Name: "note_create", Arguments: json.RawMessage(`{"title":"must not be saved","content":"rejected sibling"}`)},
		llm.ToolCall{ID: "bad", Name: "note_create", Arguments: json.RawMessage(`{"title":123,"content":"rejected-private-body"}`)},
	)
	provider := &scriptedToolProvider{responses: []*llm.ChatResponse{
		bad,
		toolResponse("corrected", "note_create", `{"title":"Corrected once","content":"verified first effect"}`),
		toolResponse("next", "note_create", `{"title":"Next once","content":"verified second effect"}`),
		textResponse(`{"version":"root_lifecycle.v1","action":"finish","message":"已保存两条笔记；尚未修改代码或运行测试。"}`),
	}}
	st, turns, request := threadControlFixture(t, provider)
	result, err := turns.Execute(t.Context(), request)
	if err != nil || result.Execution == nil || len(provider.Requests()) != 4 {
		t.Fatalf("corrected Thread did not complete its original input: %#v %v", result, err)
	}
	notes, err := st.ListNotes(t.Context(), domain.NoteFilter{RunID: result.Submission.Run.ID})
	if err != nil || len(notes) != 2 {
		t.Fatalf("rejected member executed or corrected effects lost: %#v %v", notes, err)
	}
	requests := provider.Requests()
	requireToolFeedback(t, requests[1], "note_create")
	if hasToolResults(requests[1]) {
		t.Fatal("a rejected batch acquired an execution result")
	}
	for _, req := range requests[1:] {
		if req.Metadata["protocol_repair"] != "" || !hasToolSpec(req, "note_create") {
			t.Fatal("ordinary feedback consumed a protocol repair or withdrew the offered tool")
		}
	}
	want := map[string]int{"Corrected once": 2, "Next once": 3}
	for _, note := range notes {
		index, ok := want[note.Title]
		if !ok || !hasToolResult(requests[index], note.ID) {
			t.Fatalf("unexpected or missing note receipt for %q", note.Title)
		}
		delete(want, note.Title)
	}
	list, err := st.ListRunEvents(t.Context(), result.Submission.Run.ID)
	if err != nil {
		t.Fatal(err)
	}
	for kind, want := range map[string]int{
		events.ModelFailedEvent: 0, events.ModelCompletedEvent: 4,
		events.ProtocolRepairRequestedEvent: 0, events.ProtocolRepairStartedEvent: 0,
		events.ProtocolRepairCompletedEvent: 0, events.SupervisorToolBatchEvent: 2,
		events.NoteCreatedEvent: 2, events.SupervisorRunCompletedEvent: 0,
	} {
		if got := countEventType(list, kind); got != want {
			t.Fatalf("%s=%d want=%d", kind, got, want)
		}
	}
	assertNoRejectedToolInput(t, st, result.Submission.Run, requests, "rejected-private-body", "rejected sibling")
	cp, found, err := st.GetSupervisorCheckpoint(t.Context(), result.Submission.Run.ID)
	if err != nil || !found || cp.TotalTokens != 16 || cp.RepairPhase != domain.ProtocolRepairNone {
		t.Fatalf("usage or correction closure lost: %#v %v", cp, err)
	}
	if _, err := turns.Execute(t.Context(), request); err != nil || len(provider.Requests()) != 4 {
		t.Fatal("original input confirmation replayed a corrected effect")
	}
}

func TestThreadToolFeedbackAfterSuccessfulBatchPreservesEarlierEffect(t *testing.T) {
	provider := &scriptedToolProvider{responses: []*llm.ChatResponse{
		toolResponse("bad-first", "note_create", `{"title":123}`),
		toolResponse("corrected", "note_create", `{"title":"One real effect","content":"retain me"}`),
		toolResponse("bad-second", "note_create", `{"title":456}`),
		toolResponse("corrected-again", "note_create", `{"title":"Second effect","content":"saved after feedback"}`),
		textResponse(rootActionResponse(domain.RootActionFinish, "Both notes saved.", "Done", "")),
	}}
	st, turns, request := threadControlFixture(t, provider)
	result, err := turns.Execute(t.Context(), request)
	requests := provider.Requests()
	if err != nil || len(requests) != 5 || result.Submission.Message.Status != domain.OperatorSteeringCommitted {
		t.Fatalf("second correction did not finish the same request: calls=%d err=%v", len(requests), err)
	}
	requireToolFeedback(t, requests[1], "note_create")
	requireToolFeedback(t, requests[3], "note_create")
	notes, err := st.ListNotes(t.Context(), domain.NoteFilter{RunID: result.Submission.Run.ID})
	if err != nil || len(notes) != 2 {
		t.Fatalf("notes=%d err=%v", len(notes), err)
	}
	for _, note := range notes {
		if !hasToolResult(requests[4], note.ID) || (note.Title == "One real effect") != hasToolResult(requests[3], note.ID) {
			t.Fatalf("tool result for %q was lost or replayed out of order", note.Title)
		}
	}
	eventList, err := st.ListRunEvents(t.Context(), result.Submission.Run.ID)
	if err != nil || countEventType(eventList, events.ProtocolRepairRequestedEvent) != 0 ||
		countEventType(eventList, events.NoteCreatedEvent) != 2 {
		t.Fatal("tool feedback consumed a repair or changed an accepted effect", err)
	}
}
