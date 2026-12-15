package application

import (
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

func TestSegmentContinuationFactKeepsEvidenceUntrusted(t *testing.T) {
	const canary = "untrusted-receipt-marker"
	rounds := []domain.SupervisorToolRound{segmentReceiptRound(t, 1, 1, func(int) string { return canary })}
	plan, err := minimalSupervisorSegmentReceiptPlan(rounds, 1, "session", "attempt-receipt")
	if err != nil {
		t.Fatal(err)
	}
	state := plan.continuationFact()
	if !strings.Contains(state, "same user turn") || !strings.Contains(state, "recorded_applied") || !strings.Contains(state, "unknown outcomes") {
		t.Fatal("missing continuation or outcome constraints")
	}
	altered := plan
	altered.ReceiptContent = canary
	altered.ReceiptedRounds = []domain.SupervisorToolRound{segmentReceiptRound(t, 1, 1, func(int) string { return "different" })}
	altered.ReceiptedRounds[0].Calls[0].ToolName = canary
	altered.ReceiptedRounds[0].Calls[0].CallID = canary
	if altered.continuationFact() != state || strings.Contains(state, canary) {
		t.Fatal("replayed data supplied host instructions")
	}
	for transport, role := range map[string]string{llm.HarnessTransportOpenAIResponses: "system", llm.HarnessTransportOpenAIChatCompletions: "system", llm.HarnessTransportAnthropicMessages: "user"} {
		t.Run(transport, func(t *testing.T) {
			base := llm.ChatRequest{Metadata: map[string]string{"harness_transport": transport}, Messages: []llm.Message{{Role: "user", Content: "Create the example"}}}
			req, err := supervisorRequestWithSegmentReceipt(base, plan, "session", "attempt-receipt")
			if err != nil {
				t.Fatal(err)
			}
			got := supervisorRuntimeFacts(req, llm.DefaultContextWindow(), 0, 0, nil, state)
			if len(got.Messages) != 3 || got.Messages[1].Role != "user" || !strings.Contains(got.Messages[1].Content, "untrusted_context.v1") ||
				got.Messages[1].Content != req.Messages[1].Content || got.Messages[2].Role != role || got.Messages[2].Content != supervisorRuntimeFactsPrefix+state ||
				len(got.Messages[2].ToolResults) != 0 || len(got.Messages[2].ToolCalls) != 0 || got.Messages[2].Replay != nil || estimateModelRequestTokens(got) <= estimateModelRequestTokens(req) {
				t.Fatal("receipt, budget or host authority changed")
			}
		})
	}
	hook := domain.SupervisorToolRound{Calls: []domain.SupervisorToolCall{{ProjectHook: &domain.ProjectHookCallOrigin{}}}}
	for _, other := range []supervisorSegmentReceipt{{}, {NativeRounds: rounds}, {ReceiptedRounds: rounds, NativeRounds: rounds}, {ReceiptedRounds: []domain.SupervisorToolRound{hook}}} {
		if other.continuationFact() != "" {
			t.Fatal("spurious host state when a native pair remains or only a project hook ran")
		}
	}
}
