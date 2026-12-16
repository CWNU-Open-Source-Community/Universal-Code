package application

import (
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

func TestAgentToolGateKeepsWaitAndLifecycleBoundaries(t *testing.T) {
	open := supervisorSegmentBoundaryState{}
	if err := open.checkToolResponse("", "", 0, ""); err != nil {
		t.Fatal(err)
	}
	continuation, _ := domain.NewSupervisorThreadContinueRepairReason(1)
	text, _ := domain.NewSupervisorTextToolRepairReason(1)
	legacy, _ := domain.NewSupervisorToolRequestRepairReason(1, "missing argument")
	for _, reason := range []string{continuation, text, legacy} {
		if err := open.checkToolResponse("", "", 1, reason); err != nil {
			t.Fatal(err)
		}
		if open.checkToolResponse("ask_user", "", 1, reason) == nil || open.checkToolResponse("", "child", 1, reason) == nil {
			t.Fatal("correction allowed new tools during a required wait")
		}
		for _, b := range []supervisorSegmentBoundaryState{{MaxRoundsReached: true}, {ToolBudgetZero: true}, {ContextPressure: true}} {
			if b.checkToolResponse("", "", 1, reason) == nil {
				t.Fatal("correction reopened a closed tool gate")
			}
		}
	}
	if open.checkToolResponse("", "", 1, "invalid lifecycle JSON") == nil {
		t.Fatal("a lifecycle-only response accepted native tools")
	}
}

func TestAgentToolFeedbackRequiresCurrentProposalAndRound(t *testing.T) {
	f := domain.SupervisorToolFeedback{ModelAttempt: 5, ToolRound: 1, Consecutive: 2, Reason: "invalid field"}
	if err := verifyAgentToolFeedback(f, llm.ModelAttempt{Number: 5, ToolRound: 1}); err != nil {
		t.Fatal(err)
	}
	for _, attempt := range []llm.ModelAttempt{{Number: 4, ToolRound: 1}, {Number: 5, ToolRound: 2}} {
		if verifyAgentToolFeedback(f, attempt) == nil {
			t.Fatal("stale or foreign feedback was accepted")
		}
	}
	if agentToolFeedbackFact(f, 2, true) != "" {
		t.Fatal("a newer tool result should supersede the old observation")
	}
}
