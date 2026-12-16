package llm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestMessagesPublicToolPrefaceBindsAcceptedPair(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprintf("stream-%t", stream), func(t *testing.T) {
			blocks := []json.RawMessage{
				json.RawMessage(`{"type":"text","text":"I will write the page."}`),
				json.RawMessage(`{"type":"tool_use","id":"wire","name":"workspace_change","input":{"action":"create","path":"a","content":"ok"}}`),
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				writeAnthropicMetadataFixture(w, stream, blocks, "tool_use")
			}))
			defer server.Close()
			p, err := NewAnthropicCompatibleProvider(AnthropicCompatibleConfig{Name: "deepseek", BaseURL: server.URL, APIKey: "fake", DefaultModel: anthropicReplayTestModel})
			if err != nil {
				t.Fatal(err)
			}
			response, err := anthropicReplayTestChat(t, p, ChatRequest{Messages: []Message{{Role: "user", Content: "create a"}}}, stream)
			if err != nil {
				t.Fatal(err)
			}
			if response.Replay == nil || response.Replay.AssistantText() != "I will write the page." || len(response.ToolCalls) != 1 {
				t.Fatal("public preface missing")
			}
			calls := response.ToolCalls
			calls[0].ID = "durable"
			calls[0].Arguments = json.RawMessage(`{"action":"create","path":"a","content":"accepted"}`)
			replay, err := response.Replay.BindToolCalls(calls)
			if err != nil {
				t.Fatal(err)
			}
			assistant := Message{Role: "assistant", Content: replay.AssistantText(), ToolCalls: calls, Replay: replay}
			results := Message{Role: "user", ToolResults: []ToolResult{{ToolCallID: "durable", Content: "written"}}}
			a, b, ok := replay.PublicCodingPair(assistant, results)
			if !ok || a.Replay != nil || a.Content != assistant.Content || a.ToolCalls[0].ID != "wire" || b.ToolResults[0].ToolCallID != "wire" || string(a.ToolCalls[0].Arguments) != string(calls[0].Arguments) || calls[0].ID != "durable" || results.ToolResults[0].ToolCallID != "durable" {
				t.Fatal("public projection lost binding or modified inputs")
			}
			results.ToolResults[0].ToolCallID = "different"
			if _, _, ok := replay.PublicCodingPair(assistant, results); ok {
				t.Fatal("unpaired results flattened")
			}
		})
	}
	private, calls := anthropicReplayTestState(t, "private", 1)
	if private.publicToolPreface() {
		t.Fatal("private blocks became public")
	}
	if _, _, ok := private.PublicCodingPair(Message{Role: "assistant", Replay: private, Content: private.AssistantText(), ToolCalls: calls}, Message{Role: "user"}); ok {
		t.Fatal("private state flattened")
	}
}
