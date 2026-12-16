package application_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
)

// Scheduling counts proposals. A handoff can carry only real receipts.
// The accepted input remains one message even when these counts differ.
func TestToolFeedbackMixedSegmentCarriesOnlyVerifiedResults(t *testing.T) {
	st, run, _, input := toolBoundaryFixture(t, domain.Budget{MaxTurns: 5, MaxToolCalls: 4})
	input.Content = "Read the file, then verify its contents."
	p := &scriptedToolProvider{}
	p.responses = append(p.responses, boundaryRead("first-read", 1))
	for i := 1; i < domain.MaxSupervisorToolRounds; i++ {
		p.responses = append(p.responses, toolResponse(fmt.Sprintf("discarded-%d", i), "workspace_read", `{"version":"agent-code-tools.v1","path":"private-proposal","start_line":"bad"}`))
	}
	p.responses = append(p.responses,
		textResponse(rootActionResponse(domain.RootActionContinue, "I still need to verify the file.", "", "")),
		boundaryRead("verify", 1),
		textResponse(rootActionResponse(domain.RootActionFinish, "I verified the file.", "Verified.", "")))
	turns := toolBoundaryService(st, st, p)
	result, err := turns.Execute(t.Context(), input)
	reqs := p.Requests()
	if err != nil || result.Execution == nil || len(reqs) != domain.MaxSupervisorToolRounds+3 {
		t.Fatalf("mixed handoff: requests=%d error=%v", len(reqs), err)
	}
	last := reqs[domain.MaxSupervisorToolRounds]
	assertBoundaryPrompt(t, last)
	requireToolFeedback(t, last, "workspace_read")
	next := reqs[domain.MaxSupervisorToolRounds+1]
	if !hasToolSpec(next, "workspace_read") || !strings.Contains(boundaryContextText(t, next), "README.md") {
		t.Fatal("missing accepted read at handoff")
	}
	for _, m := range next.Messages {
		if strings.Contains(m.Content, `"tool_feedback"`) {
			t.Fatal("old feedback applied to the next segment")
		}
	}
	assertNoRejectedToolInput(t, st, run, reqs, "discarded-", "private-proposal")
	assertOneBoundaryTranscriptInput(t, st, input.ThreadID, input.Content)
	log, err := st.ListRunEvents(t.Context(), run.ID)
	if err != nil || countEventType(log, events.SupervisorToolBatchEvent) != 2 || countEventType(log, events.ProtocolRepairRequestedEvent) != 0 || countEventType(log, events.ThreadTurnFailedEvent) != 0 {
		t.Fatalf("wrong handoff events: %v", err)
	}
	used, err := st.GetToolCallUsage(t.Context(), run.ID)
	if err != nil || used.Consumed != 2 {
		t.Fatalf("executions: %+v %v", used, err)
	}
}
