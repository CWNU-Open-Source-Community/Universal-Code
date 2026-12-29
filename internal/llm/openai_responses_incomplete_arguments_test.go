package llm

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestResponsesIncompleteFunctionArgumentsRemainRejectedWithUsefulReason(t *testing.T) {
	for _, tc := range []struct {
		name, arguments string
		incomplete      bool
	}{
		{"truncated file", `{"content":"unfinished`, true},
		{"invalid escape", `{"content":"\q"}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state := responsesStreamState{
				provider: "test", selectedModel: "model", upstreamModel: "model", responseID: "resp_test",
				started: true, publicItems: 1,
				items: map[string]*responsesStreamItem{},
			}
			item := responsesStreamItem{callID: "call_test", name: "workspace_change"}
			state.events = newProviderStreamEvents("test", "model", "resp_test", StreamGranularityDelta)
			state.events.start()
			state.items["fc_test"] = &item
			state.itemOrder = []string{"fc_test"}
			chunk, done, err := state.completeTool("fc_test", &item, tc.arguments)
			if err != nil || chunk == nil || done || !item.callCompleted || !item.callInvalid || len(state.toolCalls) != 0 {
				t.Fatal("malformed native arguments did not remain pending until the terminal event")
			}
			item.completed = true
			item.final = &openAIResponsesOutputItem{ID: "fc_test", Type: "function_call", Status: "completed",
				CallID: item.callID, Name: item.name, Arguments: tc.arguments}
			usage, total := 1, 2
			terminal, terminalDone, terminalErr := state.consume(mustJSON(t, openAIResponsesStreamEvent{
				Type: "response.completed", Response: openAIResponsesResponse{
					ID: "resp_test", Object: "response", Status: "completed", Model: "model",
					Usage: &openAIResponsesUsage{InputTokens: &usage, OutputTokens: &usage, TotalTokens: &total},
				},
			}))
			if terminalErr != nil || !terminalDone || terminal == nil || terminal.Done || len(terminal.ToolCalls) != 0 || terminal.Replay != nil ||
				terminal.Err == nil || ProviderErrorKind(terminal.Err) != OutcomeInvalidResponse || ProviderErrorKind(terminal.Err).Retryable() {
				t.Fatal("malformed native arguments became executable or retryable")
			}
			if terminal.Usage == nil || terminal.Usage.TotalTokens != total || len(terminal.Events) != 1 || terminal.Events[0].Type != StreamResponseFailed || terminal.Events[0].Usage != nil {
				t.Fatal("expected an accounting-only receipt on the failed chunk")
			}
			if strings.Contains(terminal.Err.Error(), "check the model output-token limit") != tc.incomplete {
				t.Fatalf("wrong incomplete argument classification: %v", terminal.Err)
			}
			if strings.Contains(terminal.Err.Error(), tc.arguments) {
				t.Fatal("argument body exposed in error")
			}
		})
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return encoded
}
