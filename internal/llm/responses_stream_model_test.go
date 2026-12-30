package llm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Exercise the provider's actual SSE adapter with a selected route alias.
// Different wire spellings are allowed between the route and the upstream;
// two distinct upstream snapshots are never one inference response.
func TestResponsesStreamKeepsUpstreamModelIdentity(t *testing.T) {
	const issued, changed = "upstream-dated-snapshot", "different-upstream-snapshot"
	for _, tc := range []struct {
		name, event, model string
		bad                bool
	}{
		{"completed_alias", "completed", issued, false},
		{"changed_completion", "completed", changed, true},
		{"changed_progress", "in_progress", changed, true},
		{"stable_progress", "in_progress", issued, false},
		{"changed_incomplete", "incomplete", changed, true},
		{"omitted_incomplete", "incomplete", "", false},
		{"changed_failure", "failed", changed, true},
		{"omitted_failure", "failed", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				emit := func(event any) {
					b, err := json.Marshal(event)
					if err != nil {
						t.Error(err)
						return
					}
					fmt.Fprintf(w, "data: %s\n\n", b)
				}
				life := func(state, model string) {
					response := map[string]any{"id": "resp_model", "object": "response", "status": state}
					if model != "" {
						response["model"] = model
					}
					if state != "in_progress" {
						response["usage"] = map[string]int{"input_tokens": 3, "output_tokens": 2, "total_tokens": 5}
					}
					if state == "failed" {
						response["error"] = map[string]string{"code": "rate_limit_exceeded"}
					}
					if state == "incomplete" {
						response["incomplete_details"] = map[string]string{"reason": "max_output_tokens"}
					}
					emit(map[string]any{"type": "response." + state, "response": response})
				}
				emit(map[string]any{"type": "response.created", "response": map[string]any{"id": "resp_model", "object": "response", "status": "in_progress", "model": issued}})
				if tc.event == "in_progress" {
					life("in_progress", tc.model)
				}
				emit(map[string]any{"type": "response.output_item.added", "item": map[string]any{"id": "fc", "type": "function_call", "status": "in_progress", "name": "read_file", "call_id": "call"}})
				emit(map[string]any{"type": "response.output_item.done", "item": map[string]any{"id": "fc", "type": "function_call", "status": "completed", "name": "read_file", "call_id": "call", "arguments": "{}"}})
				if tc.event == "in_progress" {
					life("completed", issued)
				} else {
					life(tc.event, tc.model)
				}
			}))
			defer server.Close()
			provider := newTestResponsesProvider(t, server.URL)
			chunks, err := provider.StreamChat(t.Context(), ChatRequest{Model: "local-alias", Messages: []Message{{Role: "user", Content: "hello"}}})
			if err != nil {
				t.Fatal(err)
			}
			var last ChatChunk
			for c := range chunks {
				last = c
			}
			if tc.bad {
				if last.Err == nil || ProviderErrorReason(last.Err) != ProviderFailureProtocolIncompatible || last.Done || last.Usage != nil || len(last.ToolCalls) > 0 || last.Replay != nil {
					t.Fatalf("accepted/sourced terminal from changed model: done=%t finish=%s usage=%v err=%v", last.Done, last.FinishReason, last.Usage, last.Err)
				}
				if strings.Contains(last.Err.Error(), changed) {
					t.Fatal("reported upstream-supplied identifier")
				}
				return
			}
			if last.Usage == nil || last.Usage.TotalTokens != 5 || last.Model != "local-alias" {
				t.Fatalf("lost alias-bound receipt %+v", last)
			}
			if tc.event == "failed" || tc.event == "incomplete" {
				if last.Err == nil || last.Done {
					t.Fatalf("unexpected failure terminal %+v", last)
				}
			} else if last.Err != nil || !last.Done || len(last.ToolCalls) != 1 || last.Replay == nil {
				t.Fatalf("valid snapshot was not committed: %+v", last)
			}
		})
	}
}
