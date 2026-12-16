package llm

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func TestAnthropicInvalidInputRequiresCompleteToolTerminal(t *testing.T) {
	for _, tc := range []struct {
		name, args, model, stop                     string
		noStop, noUsage, malformedPrivate, expected bool
	}{
		{name: "syntax", args: "{", expected: true},
		{name: "partial value", args: `"x"`, expected: true},
		{name: "duplicate", args: `{"key":"discard-this-value","key":0}`, expected: true},
		{name: "missing stop", args: "{", noStop: true},
		{name: "missing usage", args: "{", noUsage: true},
		{name: "unsupported finish", args: "{", stop: "end_turn"},
		{name: "output limit is distinct", args: "{", stop: "max_tokens"},
		{name: "wrong model", args: "{", model: "different"},
		{name: "incomplete private block", args: "{", malformedPrivate: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.model == "" {
				tc.model = "model"
			}
			if tc.stop == "" {
				tc.stop = "tool_use"
			}
			args, _ := json.Marshal(tc.args)
			frames := []string{fmt.Sprintf(`{"type":"message_start","message":{"id":"msg","model":%q,"usage":{"input_tokens":19,"output_tokens":0}}}`, tc.model)}
			if tc.malformedPrivate {
				frames = append(frames, `{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"private-thinking"}}`)
			} else {
				// The whole batch, even an earlier well formed call, is rejected.
				frames = append(frames, `{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"first","name":"workspace_list","input":{}}}`)
			}
			frames = append(frames, `{"type":"content_block_stop","index":0}`,
				`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"second","name":"workspace_change","input":{}}}`,
				fmt.Sprintf(`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":%s}}`, args),
				`{"type":"content_block_stop","index":1}`)
			usage := `,"usage":{"output_tokens":15}`
			if tc.noUsage {
				usage = ""
			}
			frames = append(frames, fmt.Sprintf(`{"type":"message_delta","delta":{"stop_reason":%q}%s}`, tc.stop, usage))
			if !tc.noStop {
				frames = append(frames, `{"type":"message_stop"}`)
			}
			chunks := anthropicBudgetStream(t, frames)
			last := chunks[len(chunks)-1]
			failure := NormalizeProviderError("fixture", last.Err)
			if failure == nil || failure.RejectedToolInput() != tc.expected || last.Done || last.Replay != nil || len(last.ToolCalls) != 0 ||
				strings.Contains(failure.Error(), "discard-this-value") {
				t.Fatalf("unexpected terminal: %v, eligible=%v", failure, failure.RejectedToolInput())
			}
			if tc.expected && (failure.Cause != nil || failure.Kind.Retryable() || last.Usage == nil || last.Usage.TotalTokens != 34) {
				t.Fatal("invalid input lost the accounting boundary")
			}
		})
	}
	if NewProviderError(OutcomeInvalidResponse, "fixture", "returned invalid native tool input", nil).RejectedToolInput() {
		t.Fatal("untrusted message text opted into recovery")
	}
}
