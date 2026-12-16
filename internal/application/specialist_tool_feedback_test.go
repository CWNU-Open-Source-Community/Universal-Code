package application_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

func TestSpecialistToolFeedbackTracksProposalsOutsideToolAndTransportBudgets(t *testing.T) {
	for _, rejected := range []int{6, domain.MaxSpecialistToolRounds - 1} {
		t.Run(fmt.Sprint(rejected), func(t *testing.T) {
			root := t.TempDir()
			if err := os.WriteFile(filepath.Join(root, "proof.txt"), []byte("proof from child tool\n"), 0600); err != nil {
				t.Fatal(err)
			}
			provider := &specialistTestProvider{}
			usage := llm.Usage{InputTokens: 3, OutputTokens: 2, TotalTokens: 5}
			tool := func(id, arguments string) llm.ChatResponse {
				return llm.ChatResponse{ToolCalls: []llm.ToolCall{{ID: id, Name: string(toolgateway.WorkspaceReadTool), Arguments: json.RawMessage(arguments)}}, Usage: usage}
			}
			provider.responses = append(provider.responses, tool("accepted-read", `{"version":"agent-code-tools.v1","path":"proof.txt","start_line":1,"end_line":2}`))
			for i := range rejected {
				provider.responses = append(provider.responses, tool(fmt.Sprintf("private-call-%d", i), `{"version":"agent-code-tools.v1","path":"private-rejected-file","start_line":"invalid-line","end_line":2}`))
			}
			provider.responses = append(provider.responses, llm.ChatResponse{
				Text: specialistResponse(t, domain.SpecialistAction{Version: domain.SpecialistLifecycleVersion, Kind: domain.SpecialistActionContinue, Message: "Read proof.txt and stopped further investigation."}), Usage: usage,
			})
			st, run, child, _ := newSubagentRunnerFixtureWithExternal(t, provider, domain.Budget{MaxTurns: 10, MaxToolCalls: 4}, 2, 128, false, root)
			router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
			router.RegisterProvider(provider)
			service := application.NewSpecialistExecutionService(st, router, policy.NewDefaultChecker())
			req := application.ExecuteSpecialistRequest{RunID: run.ID, AgentID: child.ID, OperationKey: "specialist-feedback-accounting", WorkspaceTools: true}
			result, err := service.ExecuteSpecialist(t.Context(), req)
			if err != nil {
				t.Fatalf("child feedback after %d model calls: %v", len(provider.requests), err)
			}
			total := rejected + 2
			if len(provider.requests) != total || result.ModelAttempts != total || result.ToolCalls != 1 || result.ToolRounds != 1 || int(result.Usage.TotalTokens) != 5*total || result.AttemptStatus != domain.AgentAttemptContinued {
				t.Fatalf("incorrect child accounting: %+v", result)
			}
			for i, request := range provider.requests[2:] {
				requireToolFeedback(t, request, "workspace_read")
				if !strings.Contains(request.Messages[0].Content, fmt.Sprintf(`"consecutive":%d,`, i+1)) {
					t.Fatal("rejection count lost")
				}
				limited := i+2 == domain.MaxSpecialistToolRounds
				if (len(request.Tools) == 0) != limited || request.Metadata["tool_round"] != "1" {
					t.Fatalf("wrong child tool boundary at %d", i)
				}
				pairs := 0
				for _, m := range request.Messages {
					if len(m.ToolResults) > 0 {
						pairs++
						if len(m.ToolResults) != 1 || m.ToolResults[0].ToolCallID != "accepted-read" || !strings.Contains(m.ToolResults[0].Content, "proof from child tool") {
							t.Fatal("changed child result")
						}
					}
				}
				if pairs != 1 {
					t.Fatal("lost or fabricated child results")
				}
			}
			assertNoRejectedToolInput(t, st, run, provider.requests, "private-call-", "private-rejected-file", "invalid-line")
			projected, err := service.ExecuteSpecialist(t.Context(), req)
			if err != nil || !projected.Replayed || projected.Usage != result.Usage || projected.ModelAttempts != total || len(provider.requests) != total {
				t.Fatalf("replay: %+v %v", projected, err)
			}
			budget, err := st.GetToolCallUsage(t.Context(), run.ID)
			if err != nil || budget.Consumed != 1 {
				t.Fatalf("shared tool budget: %+v %v", budget, err)
			}
		})
	}
}
