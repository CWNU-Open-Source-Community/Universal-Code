package llm

import (
	"net/http"
	"strings"
	"testing"
)

// The ChatGPT Chat adapter always consumes SSE. A failed terminal may carry a
// validated subscription token receipt; it never validates previously streamed
// content, even when part of a message or a tool preceded that terminal.
func TestChatGPTBufferedFailureAccounting(t *testing.T) {
	const usage = `,"usage":{"input_tokens":9,"output_tokens":3,"total_tokens":12,"input_tokens_details":{"cached_tokens":7}}`
	const failed = `"status":"failed","error":{"code":"rate_limit_exceeded","message":"fixture private detail"}`
	const limited = `"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}`
	for _, tc := range []struct {
		name, event, fields, usage string
		wantReceipt                bool
		reason                     ProviderFailureReason
	}{
		{"incomplete", "response.incomplete", limited, usage, true, ProviderFailureOutputLimit},
		{"failed", "response.failed", failed, usage, true, ProviderFailureRateLimit},
		{"failed_no_usage", "response.failed", failed, "", false, ProviderFailureRateLimit},
		{"failed_invalid_usage", "response.failed", failed, strings.Replace(usage, `"total_tokens":12`, `"total_tokens":2`, 1), false, ProviderFailureRateLimit},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := newChatGPTTestProvider(t, &chatGPTTestRuntime{token: "fixture"}, func(r *http.Request) (*http.Response, error) {
				sse := chatGPTTestSSE(chatGPTTestText("private partial answer"), map[string]any{"id": "function", "type": "function_call", "status": "completed", "namespace": ChatGPTToolNamespace, "call_id": "call", "name": "read_file", "arguments": `{}`})
				sse = sse[:strings.LastIndex(sse, "data: ")] + `data: {"type":"` + tc.event + `","response":{"id":"response-fixture","object":"response",` + tc.fields + tc.usage + `}}` + "\n\n"
				return chatGPTTestHTTPResponse(r, sse), nil
			})
			response, err := provider.Chat(t.Context(), ChatRequest{Messages: []Message{{Role: "user", Content: "hello"}}})
			if err == nil || ProviderErrorReason(err) != tc.reason || strings.Contains(err.Error(), "private") {
				t.Fatalf("unexpected error: %v (want reason %s)", err, tc.reason)
			}
			if !tc.wantReceipt {
				if response != nil {
					t.Fatalf("invalid or missing terminal usage produced receipt: %+v", response)
				}
				return
			}
			if response == nil {
				t.Fatal("lost validated terminal usage")
			}
			if response.Usage != (Usage{InputTokens: 9, OutputTokens: 3, TotalTokens: 12, CacheUsageReported: true, CacheReadTokens: 7}) ||
				response.Provider != provider.Name() || response.Model != "gpt-fixture" || response.ResponseID == "" {
				t.Fatalf("wrong accounting identity/counters: %+v", response)
			}
			if response.Text != "" || len(response.ToolCalls) != 0 || len(response.Items) != 0 || response.Replay != nil || response.CodingReplay != nil {
				t.Fatal("failed receipt promoted unaccepted content")
			}
		})
	}
}
