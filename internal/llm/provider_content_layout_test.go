package llm

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// Inspect actual dispatched JSON rather than the caller's in-memory message.
// A leading tab can distinguish a Make recipe from invalid syntax; trailing
// spaces/newlines can themselves be the subject of a coding task.
func TestProviderWirePreservesContentLayout(t *testing.T) {
	const system, user, assistant, result, blank = "\tKeep source layout.\n", "\t@echo 完了  \r\n", "    pass\n", "\tprintf 'ok'  \r\n", " \t\r\n "
	for _, kind := range []string{"openai", "responses", "anthropic", "ollama", "chatgpt"} {
		t.Run(kind, func(t *testing.T) {
			recorded := make(chan []byte, 1)
			capture := func(r *http.Request) {
				captured, err := io.ReadAll(r.Body)
				recorded <- captured
				if err != nil {
					t.Error(err)
				}
			}
			// Return an error *after* recording the bytes. No real inference or credentials.
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { capture(r); w.WriteHeader(400) }))
			defer server.Close()
			var p Provider
			model := "model"
			if kind == "chatgpt" {
				model = "gpt-fixture"
				p = newChatGPTTestProvider(t, &chatGPTTestRuntime{token: "fixture"}, func(r *http.Request) (*http.Response, error) {
					capture(r)
					return &http.Response{StatusCode: 400, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("{}")), Request: r}, nil
				})
			} else {
				p = boundaryProvider(t, kind, server.URL, server.Client())
			}
			ref := ModelRef{Provider: p.Name(), Model: model}
			rt := NewRouter(ref)
			rt.RegisterProvider(p)
			_, err := rt.ChatModelRef(t.Context(), ref, ChatRequest{Messages: []Message{
				{Role: "system", Content: system}, {Role: "user", Content: blank}, {Role: "user", Content: user},
				{Role: "assistant", Content: assistant, ToolCalls: []ToolCall{{ID: "call1", Name: "read_file", Arguments: json.RawMessage(`{}`)}}},
				{Role: "user", ToolResults: []ToolResult{{ToolCallID: "call1", Content: result}}},
			}})
			if err == nil {
				t.Fatal("fixture did not reject the request")
			}
			var captured []byte
			select {
			case captured = <-recorded:
			default:
			}
			if len(captured) == 0 {
				t.Fatalf("request not captured: %v", err)
			}
			var body any
			if e := json.Unmarshal(captured, &body); e != nil {
				t.Fatal(e)
			}
			var leaves []string
			var collect func(any)
			collect = func(v any) {
				switch v := v.(type) {
				case map[string]any:
					for _, val := range v {
						collect(val)
					}
				case []any:
					for _, val := range v {
						collect(val)
					}
				case string:
					leaves = append(leaves, v)
				}
			}
			collect(body)
			for _, want := range []string{system, user, assistant, result} {
				if !slices.Contains(leaves, want) {
					t.Errorf("absent verbatim text %q in %q", want, leaves)
				}
			}
			if slices.Contains(leaves, blank) {
				t.Fatal("whitespace-only message unexpectedly dispatched")
			}
		})
	}
}
func TestToolResultLayoutUsesOriginalByteLimit(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		ok            bool
	}{
		{"at limit", strings.Repeat(" ", MaxProviderToolResultSize-1) + "x", true},
		{"over limit", strings.Repeat(" ", MaxProviderToolResultSize) + "x", false},
		{"empty whitespace", " \t\n\u3000", false}, {"invalid UTF8", string([]byte{0xff}), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeToolResult(ToolResult{ToolCallID: " call ", Content: tc.content})
			if (err == nil) != tc.ok || (tc.ok && (got.Content != tc.content || got.ToolCallID != "call")) {
				t.Fatalf("accepted=%v retained=%d want accepted=%v bytes=%d", err == nil, len(got.Content), tc.ok, len(tc.content))
			}
		})
	}
}

// Messages is the exception for a final assistant plaintext prefill: trailing
// whitespace is invalid on providers implementing Anthropic's prefill rules.
// This is positional on the *encoded* messages, not on the last raw element.
func TestAnthropicContentLayoutPreservesValidFinalPrefill(t *testing.T) {
	const prefix = "\tThe answer begins: "
	const partial = prefix + "value\r\n\u3000"
	capture := make(chan string, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Role    string
				Content string
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Messages) == 0 || body.Messages[len(body.Messages)-1].Role != "assistant" {
			t.Errorf("invalid prefill request: %v", err)
			capture <- ""
			w.WriteHeader(400)
			return
		}
		capture <- body.Messages[len(body.Messages)-1].Content
		w.WriteHeader(400)
	}))
	defer server.Close()
	p := boundaryProvider(t, "anthropic", server.URL, server.Client())
	ref := ModelRef{Provider: p.Name(), Model: "model"}
	rt := NewRouter(ref)
	rt.RegisterProvider(p)
	_, err := rt.ChatModelRef(t.Context(), ref, ChatRequest{Messages: []Message{
		{Role: "user", Content: "Continue."}, {Role: "assistant", Content: partial}, {Role: "user", Content: " \n"},
	}})
	if err == nil {
		t.Fatal("fixture error omitted")
	}
	select {
	case actual := <-capture:
		if actual != prefix+"value" {
			t.Fatalf("prefill lost leading layout or kept forbidden suffix: %q", actual)
		}
	default:
		t.Fatal("prefill was not dispatched")
	}
}
