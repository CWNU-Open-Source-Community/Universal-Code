package application

import (
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

func TestConsumedToolCorrectionAtBoundaryAllowsSchedulingContinue(t *testing.T) {
	continuation, _ := domain.NewSupervisorThreadContinueRepairReason(1)
	textTool, _ := domain.NewSupervisorTextToolRepairReason(1)
	toolRequest, _ := domain.NewSupervisorToolRequestRepairReason(1, "missing argument")
	for _, reason := range []string{continuation, textTool, toolRequest} {
		request := supervisorToolBoundaryRequest(llm.ChatRequest{
			Tools:    []llm.ToolSpec{{Name: "workspace_apply"}},
			Messages: []llm.Message{{Role: "system", Content: "original policy"}, {Role: "user", Content: "accepted task"}},
		})
		repair := supervisorProtocolRepairRequest(request, reason,
			supervisorRepairContext{ThreadEndTurn: true, ToolRounds: domain.MaxSupervisorToolRounds, BoundaryReached: true, AllowContinue: true})
		if len(repair.Tools) != 0 || repair.Metadata["protocol_repair"] != "1" {
			t.Fatal("boundary changed tools or the consumed repair allowance")
		}
		last := repair.Messages[len(repair.Messages)-1].Content
		if !strings.Contains(repair.Messages[1].Content, "scheduling boundary") ||
			!strings.Contains(last, "Return continue") || !strings.Contains(last, "No tools are offered") ||
			strings.Contains(last, "submit that tool now") || strings.Contains(last, "Perform the needed next action") {
			t.Errorf("consumed repair %q contradicts the current no-tool boundary: %s", reason, last)
		}
	}
}

func TestPendingProtocolCorrectionAfterOnlyRejectedToolsHasAccurateBoundary(t *testing.T) {
	reason, _ := domain.NewSupervisorTextToolRepairReason(0)
	boundary := supervisorSegmentBoundaryState{Reached: true, MaxRoundsReached: true, NoAcceptedBatch: true}
	request := supervisorToolBoundaryRequest(llm.ChatRequest{Tools: []llm.ToolSpec{{Name: "workspace_read"}}}, boundary)
	repair := supervisorProtocolRepairRequest(request, reason, supervisorRepairContext{ThreadEndTurn: true, BoundaryReached: true, NoAcceptedBatch: true})
	if len(repair.Tools) != 0 || boundary.AllowsContinue() || repair.Metadata["protocol_repair"] != "1" {
		t.Fatal("rejected tools reopened a segment")
	}
	for _, m := range repair.Messages {
		for _, stale := range []string{"private-history", "context window limit", "0 tool calls remaining", "Perform the needed next action", "Return continue"} {
			if strings.Contains(m.Content, stale) {
				t.Fatalf("incorrect boundary: %s", stale)
			}
		}
	}
	if !strings.Contains(repair.Messages[0].Content, "No tool proposal") {
		t.Fatal("lost the preflight rejection boundary")
	}
}

func TestLegacyPendingToolCorrectionAtMixedSchedulingBoundary(t *testing.T) {
	reason, err := domain.NewSupervisorToolRequestRepairReason(1, "invalid argument")
	if err != nil {
		t.Fatal(err)
	}
	req := supervisorToolBoundaryRequest(llm.ChatRequest{Tools: []llm.ToolSpec{{Name: "workspace_read"}}})
	reply := supervisorProtocolRepairRequest(req, reason, supervisorRepairContext{ThreadEndTurn: true, ToolRounds: 1, BoundaryReached: true, AllowContinue: true})
	var whole string
	for _, m := range reply.Messages {
		whole += m.Content
	}
	if len(reply.Tools) != 0 || !strings.Contains(whole, "Return continue") || strings.Contains(whole, "must correct the arguments") || strings.Contains(whole, "accepted completed tool batch") {
		t.Fatal("pending repair requested unavailable tools or fabricated a receipt at handoff")
	}
}
