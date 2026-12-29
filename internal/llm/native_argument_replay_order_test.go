package llm

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

// Observe the serialized body after both router redaction and provider request
// customization. Comparing Go maps would not catch a change in member order.
func TestConfiguredMessagesKeepsGeneratedToolArgumentOrder(t *testing.T) {
	const args = `{"version":"v1","path":"foo.go","edits":[{"old":"before","new":"after"}],"count":9007199254740993}`
	for _, tc := range []struct {
		name    string
		runtime HTTPProviderRuntime
		effort  string
	}{
		{"unconfigured", nil, ""}, {"configured", effortTestRuntime{model: "deepseek-flash"}, ""},
		{"effort_only", nil, "high"}, {"configured_with_effort", effortTestRuntime{model: "deepseek-flash"}, "high"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			observed := false
			client := &http.Client{Transport: metadataTestTransport(func(req *http.Request) (*http.Response, error) {
				observed = true
				var body struct {
					Messages []struct {
						Role    string          `json:"role"`
						Content json.RawMessage `json:"content"`
					} `json:"messages"`
					OutputConfig struct {
						Effort string `json:"effort"`
					} `json:"output_config"`
					User string `json:"user"`
				}
				if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				var got json.RawMessage
				for _, message := range body.Messages {
					if message.Role != "assistant" {
						continue
					}
					var parts []struct {
						Type  string          `json:"type"`
						Input json.RawMessage `json:"input"`
					}
					if err := json.Unmarshal(message.Content, &parts); err != nil {
						t.Fatal(err)
					}
					for _, part := range parts {
						if part.Type == "tool_use" {
							got = part.Input
						}
					}
				}
				if string(got) != args {
					t.Errorf("tool argument bytes changed: %s", got)
				}
				if body.OutputConfig.Effort != tc.effort || (body.User == "fixture-user") != (tc.runtime != nil) {
					t.Fatalf("configuration lost: effort=%q user=%q", body.OutputConfig.Effort, body.User)
				}
				const reply = `{"id":"message","type":"message","role":"assistant","model":"deepseek-flash","content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(reply)), Request: req}, nil
			})}
			provider, err := NewAnthropicCompatibleProvider(AnthropicCompatibleConfig{Name: "deepseek", BaseURL: "https://api.deepseek.com/anthropic", APIKey: "fixture", DefaultModel: "deepseek-flash", Runtime: tc.runtime, HTTPClient: client})
			if err != nil {
				t.Fatal(err)
			}
			ref := ModelRef{Provider: provider.Name(), Model: "deepseek-flash"}
			router := NewRouter(ref)
			router.RegisterProvider(provider)
			_, err = router.ChatModelRef(t.Context(), ref, ChatRequest{Metadata: map[string]string{"harness_transport": HarnessTransportAnthropicMessages}, ReasoningEffort: tc.effort, Messages: []Message{
				{Role: "user", Content: "Apply the edit"},
				{Role: "assistant", ToolCalls: []ToolCall{{ID: "call", Name: "workspace_change", Arguments: json.RawMessage(args)}}},
				{Role: "user", ToolResults: []ToolResult{{ToolCallID: "call", Content: "applied"}}},
			}})
			if err != nil || !observed {
				t.Fatalf("actual transport not completed: %v", err)
			}
		})
	}
}

func TestChatGPTRouterReplaysGeneratedArgumentString(t *testing.T) {
	const args = `{ "version": "v1", "path": "scene.svg", "content": "<svg/>", "count": 9007199254740993 }`
	calls := 0
	provider := newChatGPTTestProvider(t, &chatGPTTestRuntime{token: "fixture"}, func(req *http.Request) (*http.Response, error) {
		calls++
		if calls == 1 {
			return chatGPTTestHTTPResponse(req, chatGPTTestSSE(map[string]any{"id": "item-call", "type": "function_call", "status": "completed", "namespace": ChatGPTToolNamespace, "call_id": "wire-call", "name": "workspace_change", "arguments": args})), nil
		}
		var body struct {
			Input []struct {
				Type, Arguments, Namespace string
				CallID                     string `json:"call_id"`
			} `json:"input"`
		}
		if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		replayed := false
		for _, item := range body.Input {
			if item.Type == "function_call" {
				replayed = true
				if item.CallID != "wire-call" || item.Namespace != ChatGPTToolNamespace || item.Arguments != args {
					t.Errorf("replayed call: %#v", item)
				}
			}
		}
		if !replayed {
			t.Error("missing replayed call")
		}
		return chatGPTTestHTTPResponse(req, chatGPTTestSSE(chatGPTTestText("ok"))), nil
	})
	ref := ModelRef{Provider: provider.Name(), Model: "gpt-fixture"}
	router := NewRouter(ref)
	router.RegisterProvider(provider)
	req := ChatRequest{Messages: []Message{{Role: "user", Content: "Make a scene"}}, Metadata: map[string]string{"harness_transport": HarnessTransportOpenAIResponses}}
	first, err := router.ChatModelRef(t.Context(), ref, req)
	if err != nil || len(first.ToolCalls) != 1 {
		t.Fatalf("fixture tool response: %v", err)
	}
	req.Messages = append(req.Messages, Message{Role: "assistant", ToolCalls: first.ToolCalls, Replay: first.Replay}, Message{Role: "user", ToolResults: []ToolResult{{ToolCallID: first.ToolCalls[0].ID, Content: "applied"}}})
	if _, err = router.ChatModelRef(t.Context(), ref, req); err != nil || calls != 2 {
		t.Fatalf("tool loop: %d calls, %v", calls, err)
	}
}
