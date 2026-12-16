package llm

import (
	"io"
	"strings"
	"testing"
)

func TestAnthropicToolReceiptDisagreement(t *testing.T) {
	const first = `{"type":"message_start","message":{"model":"deepseek-flash","usage":{"input_tokens":256,"cache_read_input_tokens":128,"cache_creation_input_tokens":0,"output_tokens":0}}}`
	const opening = `{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"call-example","name":"workspace_change","input":{}}}`
	const args = `{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"content\":\"never-print-me\"}"}}`
	const closed = `{"type":"content_block_stop","index":0}`
	const failure = `{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"input_tokens":128,"cache_read_input_tokens":256,"cache_creation_input_tokens":0,"output_tokens":55}}`
	const stopped = `{"type":"message_stop"}`
	for _, tc := range []struct {
		name, frame, detail         string
		retry, foreign, missingStop bool
	}{
		{"valid counts disagree", failure, "input_tokens decreased", true, false, false},
		{"cache decreased", strings.Replace(failure, `"input_tokens":128,"cache_read_input_tokens":256`, `"input_tokens":384,"cache_read_input_tokens":0`, 1), "cache_read_input_tokens decreased", true, false, false},
		{"custom provider", failure, "input_tokens decreased", false, true, false},
		{"no stop", failure, "before message_stop", false, false, true},
		{"missing read field", strings.Replace(failure, `"cache_read_input_tokens":256,`, "", 1), "input_tokens decreased", false, false, false},
		{"negative", strings.Replace(failure, `"input_tokens":128`, `"input_tokens":-1`, 1), "input_tokens is negative", false, false, false},
		{"no output", strings.Replace(failure, `"output_tokens":55`, `"output_tokens":0`, 1), "input_tokens decreased", false, false, false},
		{"not tool use", strings.Replace(failure, "tool_use", "end_turn", 1), "input_tokens decreased", false, false, false},
		{"extra terminal", failure + "\n\ndata: " + failure, "input_tokens decreased", false, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &AnthropicCompatibleProvider{name: "deepseek", baseURL: "https://api.deepseek.com/anthropic"}
			if tc.foreign {
				p.baseURL = "https://proxy.example/anthropic"
			}
			frames := []string{first, opening, args, closed, tc.frame}
			if !tc.missingStop {
				frames = append(frames, stopped)
			}
			raw := "data: " + strings.Join(frames, "\n\ndata: ") + "\n\n"
			stream, err := NewItemStreamAccumulator("local", "deepseek", "deepseek-flash")
			if err != nil {
				t.Fatal(err)
			}
			chunks := make(chan ChatChunk, 8)
			go p.readStream(t.Context(), io.NopCloser(strings.NewReader(raw)), "deepseek-flash", chunks)
			var last ChatChunk
			for c := range chunks {
				last, _, err = stream.Consume(c)
				if err != nil {
					t.Fatal(err)
				}
				if last.Done || last.Replay != nil || last.Usage != nil || len(last.ToolCalls) > 0 {
					t.Fatal("disputed receipt leaked tool calls or usage")
				}
			}
			if last.Err == nil {
				t.Fatal("missing failure")
			}
			e := NormalizeProviderError("deepseek", last.Err)
			if e.Kind.Retryable() != tc.retry || !strings.Contains(e.Error(), tc.detail) || strings.Contains(e.Error(), "never-print-me") || tc.retry && e.Reason != ProviderFailureProtocolIncompatible {
				t.Fatalf("wrong classification: %s %s %s", e.Kind, e.Reason, e.Error())
			}
		})
	}
}
