package llm

import (
	"bytes"
	"encoding/json"
	"net/http"
	"testing"
)

// Supervisor appends the current budget/read state after the tool result. It
// is host guidance, not operator input and not part of the standing policy.
func TestChatGPTPerRequestHostStateStaysAfterCompletedTools(t *testing.T) {
	type wireRequest struct {
		Instructions string            `json:"instructions"`
		Input        []json.RawMessage `json:"input"`
	}
	var observed []wireRequest
	p := newChatGPTTestProvider(t, &chatGPTTestRuntime{token: "fixture"}, func(r *http.Request) (*http.Response, error) {
		var wire wireRequest
		if err := json.NewDecoder(r.Body).Decode(&wire); err != nil {
			t.Fatal(err)
		}
		observed = append(observed, wire)
		return chatGPTTestHTTPResponse(r, chatGPTTestSSE(chatGPTTestText("ok"))), nil
	})
	for _, state := range []string{"Current output limit: 2048", "Current output limit: 1536"} {
		_, err := p.Chat(t.Context(), ChatRequest{Messages: []Message{
			{Role: "system", Content: "Keep the operator's scope"}, {Role: "system", Content: "Use native tools"},
			{Role: "user", Content: "Read the file"},
			{Role: "assistant", ToolCalls: []ToolCall{{ID: "call", Name: "workspace_read", Arguments: json.RawMessage(`{"path":"README.md"}`)}}},
			{Role: "user", ToolResults: []ToolResult{{ToolCallID: "call", Content: "first line"}}},
			{Role: "system", Content: state},
		}})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(observed) != 2 {
		t.Fatalf("observed %d requests", len(observed))
	}
	for i, wire := range observed {
		if wire.Instructions != "Keep the operator's scope\n\nUse native tools" {
			t.Fatalf("request %d polluted the standing instructions: %q", i, wire.Instructions)
		}
		if len(wire.Input) != 4 {
			t.Fatalf("request %d input length = %d", i, len(wire.Input))
		}
		var head, call, result, advisory map[string]any
		for j, out := range []*map[string]any{&head, &call, &result, &advisory} {
			if err := json.Unmarshal(wire.Input[j], out); err != nil {
				t.Fatal(err)
			}
		}
		if head["role"] != "user" || call["type"] != "function_call" || call["namespace"] != ChatGPTToolNamespace || result["type"] != "function_call_output" || result["call_id"] != call["call_id"] || advisory["role"] != "system" || advisory["content"] != []string{"Current output limit: 2048", "Current output limit: 1536"}[i] {
			t.Fatalf("input sequence or authority changed: %s", wire.Input)
		}
	}
	for i := range 3 {
		if !bytes.Equal(observed[0].Input[i], observed[1].Input[i]) {
			t.Fatalf("history item %d changed before advisory", i)
		}
	}
}

func TestChatGPTSystemProjectionKeepsHistoryAndFallback(t *testing.T) {
	p := newChatGPTTestProvider(t, &chatGPTTestRuntime{token: "fixture"}, nil)
	for _, tc := range []struct {
		name         string
		messages     []Message
		instructions string
		roles        []string
		bodies       []string
	}{
		{"only-policy", []Message{{Role: "system", Content: "a"}, {Role: "system", Content: "b"}}, "a\n\nb", []string{"user"}, []string{"Hello"}},
		{"starts-with-user", []Message{{Role: "user", Content: "q"}, {Role: "system", Content: "late host state"}, {Role: "assistant", Content: "a"}}, "", []string{"user", "system", "assistant"}, []string{"q", "late host state", "a"}},
		{"preserve-developer-boundary", []Message{{Role: "developer", Content: "policy"}, {Role: "system", Content: "later"}, {Role: "user", Content: "q"}}, "", []string{"developer", "system", "user"}, []string{"policy", "later", "q"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, wire, err := p.prepareRequest(ChatRequest{Messages: tc.messages}, false)
			if err != nil {
				t.Fatal(err)
			}
			if wire.Instructions != tc.instructions || len(wire.Input) != len(tc.roles) {
				t.Fatalf("instructions=%q input=%v", wire.Instructions, wire.Input)
			}
			for i, item := range wire.Input {
				msg := item.(map[string]any)
				if msg["role"] != tc.roles[i] || msg["content"] != tc.bodies[i] {
					t.Fatalf("position %d = %v", i, msg)
				}
			}
		})
	}
}
