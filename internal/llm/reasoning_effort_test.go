package llm

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
)

type effortTestRuntime struct {
	model              string
	reasoning          map[string]any
	levels             []string
	baseURL, transport string
}

func (r effortTestRuntime) ModelReasoningEfforts(baseURL, transport, model string) ([]string, bool) {
	return r.levels, model == r.model && r.levels != nil &&
		(r.baseURL == "" || r.baseURL == baseURL) && (r.transport == "" || r.transport == transport)
}

func (r effortTestRuntime) MapModel(string) (string, error)                 { return r.model, nil }
func (effortTestRuntime) ResolveCredential(context.Context) (string, error) { return "fixture", nil }
func (effortTestRuntime) BindingDigest() string                             { return strings.Repeat("b", 64) }
func (r effortTestRuntime) Apply(_ string, _ http.Header, body map[string]any) error {
	if body != nil {
		if _, exists := body["reasoning"]; exists {
			return fmt.Errorf("runtime conflict")
		}
		if r.reasoning != nil {
			body["reasoning"] = r.reasoning
		}
		body["user"] = "fixture-user"
	}
	return nil
}

func TestReasoningEffortBoundToEndpointAndWireModel(t *testing.T) {
	for _, tc := range []struct{ endpoint, model, want string }{
		{"https://api.deepseek.com/anthropic/v1/messages", "deepseek-flash", "none low high max"},
		{"https://api.deepseek.com/v1/responses", "deepseek-v4-flash", "none low high max"},
		{"https://api.deepseek.com:443/responses", "deepseek-v4-pro", "none low high max"},
		{"https://api.deepseek.com/v1/chat/completions", "deepseek-flash", ""},
		{"https://api.deepseek.com/v1/responses", "other-model", ""},
		{"https://api.deepseek.com.example.test/v1/responses", "deepseek-flash", ""},
		{"https://api.deepseek.com:8443/v1/responses", "deepseek-flash", ""},
		{"https://api.deepseek.com/%76%31/responses", "deepseek-flash", ""},
		{"https://api.deepseek.com/proxy/responses", "deepseek-flash", ""},
		{"https://api.openai.com/v1/responses", "gpt-6.3-astra", "low medium high xhigh max"},
		{"https://api.openai.com/v1/chat/completions", "gpt-6-luna", "none"},
		{"https://api.openai.com/v1/chat/completions", "gpt-6.1-terra", ""},
		{"https://api.openai.com/v1/responses", "gpt-6.1-sol", "low medium high xhigh max"},
		{"https://api.openai.com/v1/responses", "gpt-5.4", "none low medium high xhigh"},
		{"https://api.openai.com/v1/responses", "deepseek-flash", ""},
		{"https://api.anthropic.com/v1/messages", "claude-opus-5-5", "low medium high xhigh max"},
		{"https://api.anthropic.com/v1/messages", "claude-fable-5-2", "low medium high xhigh max"},
		{"https://api.anthropic.com/v1/messages", "claude-sonnet-4-6", "low medium high max"},
		{"https://api.anthropic.com/v1/messages", "claude-sonnet-4", ""},
	} {
		if got := strings.Join(reasoningPolicyFor(tc.endpoint, tc.model).levels, " "); got != tc.want {
			t.Errorf("%s %s levels = %q, want %q", tc.endpoint, tc.model, got, tc.want)
		}
	}
}

func TestReasoningEffortCatalogPrecedesDefaults(t *testing.T) {
	const endpoint = "https://api.deepseek.com/v1/responses"
	runtime := effortTestRuntime{model: "deepseek-v4-flash", levels: []string{"high"}}
	binding := (&OpenAIResponsesProvider{runtime: &runtime, baseURL: endpoint}).reasoningBinding()
	got := binding.levels("alias")
	if !slices.Equal(got, []string{"high"}) {
		t.Fatalf("upstream declaration was ignored: %v", got)
	}
	got[0] = "medium"
	messages := (&AnthropicCompatibleProvider{runtime: &runtime, baseURL: "https://api.deepseek.com/anthropic"}).reasoningBinding()
	if !slices.Equal(messages.levels("alias"), []string{"none", "high"}) {
		t.Fatal("Messages should retain its independent thinking switch")
	}
	wire := map[string]string{"model": runtime.model}
	if _, err := providerRequestPayload(binding, "fixture", wire, "high"); err != nil {
		t.Fatalf("an advertised level cannot be sent: %v", err)
	}
	if _, err := providerRequestPayload(binding, "fixture", wire, "max"); err == nil {
		t.Fatal("provider accepted an unadvertised level from its static defaults")
	}
	for _, invalid := range [][]string{{}, {"low", "invalid"}, {"none", ""}, {"high", "high"}} {
		runtime.levels = invalid
		if len(binding.levels("alias")) != 0 {
			t.Fatal("invalid catalog declaration admitted")
		}
	}
	runtime.levels = []string{"medium"}
	const proxy = "https://custom.example/proxy"
	for _, tc := range []struct {
		binding reasoningBinding
		field   string
	}{
		{(&AnthropicCompatibleProvider{runtime: runtime, baseURL: proxy}).reasoningBinding(), "output_config"},
		{(&OpenAIResponsesProvider{runtime: runtime, baseURL: proxy}).reasoningBinding(), "reasoning"},
	} {
		raw, err := providerRequestPayload(tc.binding, "fixture", wire, "medium")
		var body map[string]any
		if err != nil || json.Unmarshal(raw, &body) != nil {
			t.Fatalf("catalog-backed request encoding failed: %v", err)
		}
		options, _ := body[tc.field].(map[string]any)
		if options["effort"] != "medium" || body["thinking"] != nil {
			t.Fatalf("custom endpoint inherited a vendor setting from its model name: %s", raw)
		}
	}
}

func TestReasoningEffortSavedCatalogRequiresActualAdapterBinding(t *testing.T) {
	const base = "https://custom.example/gateway"
	runtime := effortTestRuntime{model: "mapped", levels: []string{"medium"}, baseURL: base}
	for _, tc := range []struct {
		transport string
		binding   reasoningBinding
	}{
		{HarnessTransportAnthropicMessages, (&AnthropicCompatibleProvider{runtime: &runtime, baseURL: base}).reasoningBinding()},
		{HarnessTransportOpenAIChatCompletions, (&OpenAICompatibleProvider{runtime: &runtime, baseURL: base}).reasoningBinding()},
		{HarnessTransportOpenAIResponses, (&OpenAIResponsesProvider{runtime: &runtime, baseURL: base}).reasoningBinding()},
	} {
		for _, saved := range []struct {
			baseURL, transport string
			valid              bool
		}{
			{base, tc.transport, true},
			{base + "/another", tc.transport, false},
			{base, "another-transport", false},
		} {
			runtime.baseURL, runtime.transport = saved.baseURL, saved.transport
			advertised := slices.Contains(tc.binding.levels("alias"), "medium")
			_, err := providerRequestPayload(tc.binding, "fixture", map[string]string{"model": runtime.model}, "medium")
			if advertised != saved.valid || (err == nil) != saved.valid {
				t.Errorf("%s advertised=%v, request error=%v for saved catalog %+v", tc.transport, advertised, err, saved)
			}
		}
	}
}

func TestReasoningEffortFreshDiscoveryOverridesSavedCatalogByWireModel(t *testing.T) {
	const endpoint = "https://api.deepseek.com/v1/responses"
	runtime := effortTestRuntime{model: "deepseek-v4-flash", levels: []string{"low"}}
	wire := map[string]string{"model": runtime.model}
	for _, tc := range []struct {
		key    string
		levels []string
		want   []string
	}{
		{runtime.model, []string{"high"}, []string{"high"}},
		{runtime.model, []string{"none", "high"}, []string{"none", "high"}},
		{runtime.model, []string{}, nil},
		{runtime.model, nil, []string{"low"}},
		{"alias", []string{"high"}, []string{"low"}},
	} {
		discovered := map[string]CatalogModel{tc.key: {ID: tc.key, ReasoningEfforts: tc.levels}}
		p := OpenAIResponsesProvider{baseURL: endpoint, runtime: runtime, discovered: discovered}
		if got := p.reasoningBinding().levels("alias"); !slices.Equal(got, tc.want) {
			t.Fatalf("unexpected discovered levels: %v, want %v", got, tc.want)
		}
		for _, level := range []string{"low", "high", "max", "none", ""} {
			_, err := providerRequestPayload(p.reasoningBinding(), "fixture", wire, level)
			if (err == nil) != (level == "" || slices.Contains(tc.want, level)) {
				t.Fatalf("request and advertised levels disagree for %q, levels=%v", level, tc.want)
			}
		}
	}
}

func TestReasoningEffortDeepSeekResponsesProbeRestrictsDispatch(t *testing.T) {
	ref := ModelRef{Provider: "custom", Model: "alias"}
	runtime := effortTestRuntime{model: "deepseek-v4-flash", reasoning: map[string]any{"effort": "none"}}
	var sent []string
	p, err := NewOpenAIResponsesProvider(OpenAIResponsesConfig{
		Name: ref.Provider, BaseURL: "https://api.deepseek.com/v1/responses", DefaultModel: ref.Model, Runtime: runtime,
		HTTPClient: &http.Client{Transport: deepSeekFormatCapture(func(r *http.Request) (*http.Response, error) {
			var body struct {
				Model     string            `json:"model"`
				Reasoning map[string]string `json:"reasoning"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				return nil, err
			}
			if body.Model != runtime.model {
				t.Errorf("wrong probe or inference model %q", body.Model)
			}
			sent = append(sent, body.Reasoning["effort"])
			status, payload := http.StatusOK, effortResponsesFixture(false, false)
			if len(sent) == 1 {
				status = http.StatusBadRequest
				payload = `{"error":{"param":"reasoning.effort","supported_values":["high"]}}`
			}
			return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(payload)), Request: r}, nil
		})},
	})
	if err != nil {
		t.Fatal(err)
	}
	router := NewRouter(ref)
	router.RegisterProvider(p)
	detected, source, err := router.DetectModel(t.Context(), ref, true)
	if err != nil || source != "probe" || !router.SetDetectedModel(ref, detected) {
		t.Fatalf("failed to bind the probe: source=%q err=%v", source, err)
	}
	if got := router.ReasoningEfforts(ref); !slices.Equal(got, []string{"high"}) {
		t.Fatalf("expected exactly the validated effort, got %v", got)
	}
	if _, err := router.ChatModelRef(t.Context(), ref, ChatRequest{ReasoningEffort: "none"}); err == nil || len(sent) != 1 {
		t.Fatal("unconfirmed none reached the Responses endpoint")
	}
	if _, err := router.StreamChatModelRef(t.Context(), ref, ChatRequest{ReasoningEffort: "none"}); err == nil || len(sent) != 1 {
		t.Fatal("unconfirmed none reached the streaming Responses endpoint")
	}
	if _, err := router.ChatModelRef(t.Context(), ref, ChatRequest{ReasoningEffort: "high"}); err != nil ||
		len(sent) != 2 || sent[1] != "high" || runtime.reasoning["effort"] != "none" {
		t.Fatalf("confirmed effort did not override the saved default for this request: sent=%v err=%v", sent, err)
	}
}

func TestReasoningEffortChatWire(t *testing.T) {
	for _, stream := range []bool{false, true} {
		for _, base := range []string{"https://api.openai.com", "https://custom.example/proxy"} {
			t.Run(fmt.Sprintf("%s/stream=%t", base, stream), func(t *testing.T) {
				var captured map[string]any
				runtime := effortTestRuntime{model: "gpt-5.4", levels: []string{"low"}}
				provider, err := NewOpenAICompatibleProvider(OpenAICompatibleConfig{
					Name: "mapped", BaseURL: base, DefaultModel: "alias", Runtime: runtime,
					HTTPClient: &http.Client{Transport: deepSeekFormatCapture(func(r *http.Request) (*http.Response, error) {
						if err := json.NewDecoder(r.Body).Decode(&captured); err != nil {
							return nil, err
						}
						kind := "application/json"
						payload := `{"model":"gpt-5.4","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":2,"completion_tokens":1,"total_tokens":3}}`
						if stream {
							kind = "text/event-stream"
							payload = "data: " + strings.Replace(payload, `"message"`, `"delta"`, 1) + "\n\ndata: [DONE]\n\n"
						}
						return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{kind}}, Body: io.NopCloser(strings.NewReader(payload)), Request: r}, nil
					})},
				})
				if err != nil {
					t.Fatal(err)
				}
				provider.discovered = map[string]CatalogModel{runtime.model: {ID: runtime.model, ReasoningEfforts: []string{"medium"}}}
				if !slices.Equal(provider.reasoningBinding().levels("alias"), []string{"medium"}) {
					t.Fatal("the advertised levels must match the mapped catalog")
				}
				req := ChatRequest{ReasoningEffort: "medium", Temperature: .4, MaxTokens: 500}
				if stream {
					chunks, err := provider.StreamChat(t.Context(), req)
					if err != nil {
						t.Fatal(err)
					}
					for chunk := range chunks {
						if chunk.Err != nil {
							t.Fatal(chunk.Err)
						}
					}
				} else if _, err := provider.Chat(t.Context(), req); err != nil {
					t.Fatal(err)
				}
				if captured["reasoning_effort"] != "medium" || captured["reasoning"] != nil || captured["model"] != runtime.model {
					t.Fatalf("bad Chat Completions payload: %v", captured)
				}
				if base == "https://api.openai.com" {
					if captured["temperature"] != nil || captured["max_tokens"] != nil || captured["max_completion_tokens"] != float64(500) {
						t.Fatalf("incompatible OpenAI sampling or token fields: %v", captured)
					}
				} else if captured["temperature"] != .4 || captured["max_tokens"] != float64(500) || captured["max_completion_tokens"] != nil {
					t.Fatalf("custom endpoint inherited OpenAI-only settings: %v", captured)
				}
			})
		}
	}
}

func TestReasoningEffortClaudeKeepsOutputFormat(t *testing.T) {
	const endpoint = "https://api.anthropic.com/v1/messages"
	wire := map[string]any{
		"model": "claude-opus-5-5", "temperature": 0.5,
		"output_config": map[string]any{"format": map[string]string{"type": "json_schema"}},
	}
	binding := (&AnthropicCompatibleProvider{baseURL: endpoint}).reasoningBinding()
	raw, err := providerRequestPayload(binding, "", wire, "xhigh")
	var body map[string]any
	if err != nil || json.Unmarshal(raw, &body) != nil {
		t.Fatalf("failed to encode Claude request: %v", err)
	}
	output, _ := body["output_config"].(map[string]any)
	thinking, _ := body["thinking"].(map[string]any)
	if output["effort"] != "xhigh" || output["format"] == nil || thinking["type"] != "adaptive" || body["temperature"] != nil {
		t.Fatalf("invalid Claude effort request: %s", raw)
	}
}

func TestReasoningEffortMessagesWire(t *testing.T) {
	for _, stream := range []bool{false, true} {
		for _, effort := range []string{"", "none", "low", "high", "max"} {
			t.Run(fmt.Sprintf("stream=%t/effort=%s", stream, effort), func(t *testing.T) {
				var captured []map[string]any
				p, err := NewAnthropicCompatibleProvider(AnthropicCompatibleConfig{
					Name: "deepseek", BaseURL: "https://api.deepseek.com/anthropic",
					APIKey: "fixture", DefaultModel: "deepseek-flash", DisableThinking: true,
					HTTPClient: &http.Client{Transport: deepSeekFormatCapture(func(r *http.Request) (*http.Response, error) {
						if r.URL.String() != "https://api.deepseek.com/anthropic/v1/messages" {
							t.Error("unexpected Messages endpoint")
						}
						var body map[string]any
						if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
							return nil, err
						}
						captured = append(captured, body)
						blocks := []json.RawMessage{json.RawMessage(`{"type":"text","text":"ok"}`)}
						stop := "end_turn"
						if len(captured) == 1 && effort != "" && effort != "none" {
							blocks = []json.RawMessage{
								json.RawMessage(`{"type":"thinking","thinking":"private-thinking","signature":"private-signature"}`),
								json.RawMessage(`{"type":"tool_use","id":"tool1","name":"inspect","input":{}}`),
							}
							stop = "tool_use"
						}
						payload, _ := json.Marshal(map[string]any{"id": "msg1", "model": "deepseek-flash", "content": blocks, "stop_reason": stop, "usage": map[string]int{"input_tokens": 3, "output_tokens": 2}})
						kind := "application/json"
						if stream {
							kind = "text/event-stream"
							events := anthropicReplayTestSSE(t, "msg1", blocks, stop)
							payload = []byte("data: " + strings.ReplaceAll(strings.Join(events, "\n\ndata: "), anthropicReplayTestModel, "deepseek-flash") + "\n\n")
						}
						return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{kind}}, Body: io.NopCloser(bytes.NewReader(payload)), Request: r}, nil
					})},
				})
				if err != nil {
					t.Fatal(err)
				}
				req := ChatRequest{ReasoningEffort: effort, Messages: []Message{{Role: "user", Content: "check"}}}
				response, err := anthropicReplayTestChat(t, p, req, stream)
				if err != nil {
					t.Fatal(err)
				}
				assertAnthropicReplayPrivate(t, response)
				thinking := "disabled"
				if effort != "" && effort != "none" {
					thinking = "enabled"
					if response.Replay == nil || len(response.ToolCalls) != 1 {
						t.Fatal("no tool replay")
					}
					req.Messages = append(req.Messages,
						Message{Role: "assistant", Replay: response.Replay, ToolCalls: response.ToolCalls},
						Message{Role: "user", ToolResults: []ToolResult{{ToolCallID: "tool1", Content: "result"}}})
					response, err = anthropicReplayTestChat(t, p, req, stream)
					if err != nil {
						t.Fatal(err)
					}
					history, _ := json.Marshal(captured[1]["messages"])
					if !bytes.Contains(history, []byte("private-thinking")) || !bytes.Contains(history, []byte("private-signature")) {
						t.Fatal("signed thinking was lost before Messages tool continuation")
					}
				}
				if response.Text != "ok" || response.Replay != nil {
					t.Fatal("unexpected public reply")
				}
				for _, body := range captured {
					flags, _ := body["thinking"].(map[string]any)
					output, _ := body["output_config"].(map[string]any)
					sentStream, _ := body["stream"].(bool)
					if body["model"] != "deepseek-flash" || sentStream != stream || flags["type"] != thinking ||
						(thinking == "enabled" && output["effort"] != effort) || (thinking == "disabled" && output["effort"] != nil) ||
						body["reasoning"] != nil || body["reasoning_effort"] != nil {
						t.Errorf("unexpected Messages settings: stream=%t thinking=%v output=%v", sentStream, flags, output)
					}
				}
			})
		}
	}
}

func effortResponsesFixture(stream, tools bool) string {
	const reason = `{"id":"r1","type":"reasoning","content":[{"type":"reasoning_text","text":"private-thinking"}],"summary":[]}`
	const call = `{"id":"f1","type":"function_call","status":"completed","call_id":"wire1","name":"inspect","arguments":"{}"}`
	const message = `{"id":"m1","type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":"ok"}]}`
	items := message
	if tools {
		items = reason + "," + call
	}
	terminal := `{"id":"resp1","object":"response","status":"completed","model":"deepseek-flash","output":[` + items + `],"usage":{"input_tokens":5,"output_tokens":3,"total_tokens":8}}`
	if !stream {
		return terminal
	}
	events := []string{`{"type":"response.created","response":{"id":"resp1","object":"response","status":"in_progress","model":"deepseek-flash"}}`}
	if tools {
		events = append(events,
			`{"type":"response.output_item.added","item":{"id":"r1","type":"reasoning"}}`,
			`{"type":"response.reasoning_text.delta","item_id":"r1","delta":"private-thinking"}`,
			`{"type":"response.output_item.done","item":`+reason+`}`,
			`{"type":"response.output_item.added","item":{"id":"f1","type":"function_call","status":"in_progress","call_id":"wire1","name":"inspect","arguments":""}}`,
			`{"type":"response.function_call_arguments.done","item_id":"f1","name":"inspect","arguments":"{}"}`,
			`{"type":"response.output_item.done","item":`+call+`}`)
	} else {
		events = append(events,
			`{"type":"response.output_item.added","item":{"id":"m1","type":"message","status":"in_progress","role":"assistant"}}`,
			`{"type":"response.output_text.delta","item_id":"m1","delta":"ok"}`,
			`{"type":"response.output_item.done","item":`+message+`}`)
	}
	events = append(events, `{"type":"response.completed","response":`+terminal+`}`)
	return "data: " + strings.Join(events, "\n\ndata: ") + "\n\n"
}

func TestReasoningEffortResponsesRejectMalformedPrivateReplay(t *testing.T) {
	for _, fields := range []string{
		`"content":[]`,
		`"content":[{"type":"output_text","text":"private"}]`,
		`"content":[{"type":"reasoning_text","text":null}]`,
		`"content":[{"type":"reasoning_text","text":"a","text":"b"}]`,
		`"content":[{"type":"reasoning_text","text":"a","extra":true}]`,
		`"content":[{"type":"reasoning_text","text":"a"}],"encrypted_content":"b"`,
	} {
		raw := json.RawMessage(`{"id":"r1","type":"reasoning",` + fields + "}")
		if err := validateReplayOpaque(providerReplayPart{ID: "r1", Kind: "reasoning", Opaque: raw}); err == nil {
			t.Errorf("malformed private reasoning was accepted: %s", fields)
		}
	}
}

func TestReasoningEffortResponsesOverrideAndPrivateToolReplay(t *testing.T) {
	for _, stream := range []bool{false, true} {
		t.Run(fmt.Sprintf("stream=%t", stream), func(t *testing.T) {
			runtime := effortTestRuntime{model: "deepseek-v4-flash", reasoning: map[string]any{"effort": "none", "summary": "auto"}}
			var captured []map[string]any
			p, err := NewOpenAIResponsesProvider(OpenAIResponsesConfig{
				Name: "custom", BaseURL: "https://api.deepseek.com/v1/responses", DefaultModel: "local-route", Runtime: runtime,
				HTTPClient: &http.Client{Transport: deepSeekFormatCapture(func(r *http.Request) (*http.Response, error) {
					var body map[string]any
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						return nil, err
					}
					captured = append(captured, body)
					payload := effortResponsesFixture(stream, len(captured) == 1)
					kind := "application/json"
					if stream {
						kind = "text/event-stream"
					}
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{kind}}, Body: io.NopCloser(strings.NewReader(payload)), Request: r}, nil
				})},
			})
			if err != nil {
				t.Fatal(err)
			}
			ref := ModelRef{Provider: p.Name(), Model: "local-route"}
			router := NewRouter(ref)
			router.RegisterProvider(p)
			if !slices.Equal(router.ReasoningEfforts(ref), []string{"none", "low", "high", "max"}) {
				t.Fatal("mapped route lacks supported efforts")
			}
			do := func(req ChatRequest) *ChatResponse {
				t.Helper()
				if !stream {
					response, err := router.ChatModelRef(t.Context(), ref, req)
					if err != nil {
						t.Fatal(err)
					}
					assertAnthropicReplayPrivate(t, response)
					return response
				}
				chunks, err := router.StreamChatModelRef(t.Context(), ref, req)
				if err != nil {
					t.Fatal(err)
				}
				response := &ChatResponse{}
				for chunk := range chunks {
					assertAnthropicReplayPrivate(t, chunk)
					if chunk.Err != nil {
						t.Fatal(chunk.Err)
					}
					response.Text += chunk.Text
					if chunk.Done {
						response.ToolCalls, response.Replay = chunk.ToolCalls, chunk.Replay
					}
				}
				return response
			}
			req := ChatRequest{ReasoningEffort: "max", Messages: []Message{{Role: "user", Content: "check"}},
				Tools: []ToolSpec{{Name: "inspect", Parameters: json.RawMessage(`{"type":"object"}`)}}}
			first := do(req)
			if first.Replay == nil || len(first.ToolCalls) != 1 || first.Text != "" {
				t.Fatal("missing private tool continuation")
			}
			first.ToolCalls[0].ID = "local_call"
			replay, err := first.Replay.BindToolCalls(first.ToolCalls)
			if err != nil {
				t.Fatal(err)
			}
			encoded, err := replay.EncodeForStore()
			if err != nil {
				t.Fatal(err)
			}
			restored, err := DecodeProviderReplay(encoded)
			if err != nil {
				t.Fatal(err)
			}
			req.Messages = append(req.Messages, Message{Role: "assistant", ToolCalls: first.ToolCalls, Replay: restored},
				Message{Role: "user", ToolResults: []ToolResult{{ToolCallID: "local_call", Content: "ok"}}})
			if _, _, err := openAIResponsesReplayInput(req.Messages[1], restored, false); err == nil {
				t.Fatal("private plain text admitted to another transport")
			}
			if next := do(req); next.Text != "ok" || next.Replay != nil {
				t.Fatal("continuation failed")
			}
			history, _ := json.Marshal(captured[1]["input"])
			if !bytes.Contains(history, []byte(`"text":"private-thinking"`)) || bytes.Contains(history, []byte("local_call")) ||
				bytes.Count(history, []byte(`"call_id":"wire1"`)) != 2 {
				t.Fatal("lost private reasoning or tool pairing")
			}
			for _, effort := range []string{"low", "high", "none", ""} {
				do(ChatRequest{ReasoningEffort: effort})
			}
			for index, want := range []string{"max", "max", "low", "high", "none", "none"} {
				body := captured[index]
				got, _ := body["reasoning"].(map[string]any)
				if body["model"] != "deepseek-v4-flash" || body["user"] != "fixture-user" || body["stream"] != stream ||
					body["reasoning_effort"] != nil || body["thinking"] != nil || got["effort"] != want || got["summary"] != "auto" {
					t.Fatalf("wire request %d: reasoning=%v, want %s", index, got, want)
				}
			}
			if runtime.reasoning["effort"] != "none" {
				t.Fatal("saved provider default changed")
			}
			if _, err := p.Chat(t.Context(), ChatRequest{ReasoningEffort: "medium"}); err == nil || len(captured) != 6 {
				t.Fatal("invalid effort reached HTTP")
			}
		})
	}
}
