package llm

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

type metadataTestTransport func(*http.Request) (*http.Response, error)

func (f metadataTestTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestOpenAIOutputCapacityReachesActualWireWithoutRunBudget(t *testing.T) {
	for _, transport := range []string{"chat", "responses"} {
		t.Run(transport, func(t *testing.T) {
			field := "max_completion_tokens"
			if transport == "responses" {
				field = "max_output_tokens"
			}
			requests := make(chan map[string]any, 3)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
					w.WriteHeader(http.StatusBadRequest)
					return
				}
				requests <- body
				w.Header().Set("Content-Type", "application/json")
				if transport == "responses" {
					_, _ = w.Write([]byte(`{"id":"r","object":"response","status":"completed","model":"gpt-6.1-sol","output":[{"id":"m","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":5,"output_tokens":2,"total_tokens":7}}`))
				} else {
					_, _ = w.Write([]byte(`{"id":"c","model":"gpt-6.1-sol","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":2,"total_tokens":7}}`))
				}
			}))
			defer srv.Close()
			destination, _ := url.Parse(srv.URL)
			client := &http.Client{Transport: metadataTestTransport(func(r *http.Request) (*http.Response, error) {
				copied := r.Clone(r.Context())
				u := *r.URL
				u.Scheme, u.Host = destination.Scheme, destination.Host
				copied.URL = &u
				return http.DefaultTransport.RoundTrip(copied)
			})}
			var p Provider
			var err error
			if transport == "responses" {
				p, err = NewOpenAIResponsesProvider(OpenAIResponsesConfig{Name: "official-openai", BaseURL: "https://api.openai.com/v1/responses", APIKey: "synthetic-key", DefaultModel: "gpt-6.1-sol", HTTPClient: client})
			} else {
				p, err = NewOpenAICompatibleProvider(OpenAICompatibleConfig{Name: "official-openai", BaseURL: "https://api.openai.com/v1/chat/completions", APIKey: "synthetic-key", DefaultModel: "gpt-6.1-sol", HTTPClient: client})
			}
			if err != nil {
				t.Fatal(err)
			}
			ref := ModelRef{Provider: "official-openai", Model: "gpt-6.1-sol"}
			router := NewRouter(ref)
			router.RegisterProvider(p)
			req, err := router.PrepareModelRequest(ref, ChatRequest{Messages: []Message{{Role: "user", Content: "hello"}}})
			if err != nil {
				t.Fatal(err)
			}
			if req.AllowsDefaultOutput() {
				t.Fatal("known output capacity would be omitted")
			}
			// Same no-budget preparation branch used by AgentRunner.
			window, _ := req.PreparedContextWindow()
			for _, tc := range []struct{ requested, want int }{{0, 128000}, {768, 768}, {200000, 128000}} {
				req.MaxTokens = tc.requested
				req.MaxTokens = req.PlannedOutputTokens(window)
				if _, err = router.ChatModelRef(t.Context(), ref, req); err != nil {
					t.Fatal(err)
				}
				body := <-requests
				if body[field] != float64(tc.want) || body["max_tokens"] != nil {
					t.Fatalf("request %d: %s=%v max_tokens=%v, want %d", tc.requested, field, body[field], body["max_tokens"], tc.want)
				}
			}
		})
	}
}

func TestOfficialGeminiModelOutputMetadata(t *testing.T) {
	for _, endpoint := range []string{
		"https://generativelanguage.googleapis.com/v1beta/openai/chat/completions",
		"https://generativelanguage.googleapis.com/v1beta/openai",
		"https://generativelanguage.googleapis.com/v1beta/openai/",
	} {
		for model, window := range map[string]int{
			"gemini-4-carbon": 512_000, "gemini-4-neon": 512_000, "gemini-4-hydrogen": 1_000_000,
		} {
			w := httpModelContextWindow(endpoint, model, HarnessTransportOpenAIChatCompletions, nil, false)
			if w.Validate() != nil || w.WindowTokens != window || w.DefaultOutputTokens != 8_192 ||
				w.MaxOutputTokens != 65_536 || w.Source != "local_model_default" {
				t.Fatalf("metadata %s at %s: %#v", model, endpoint, w)
			}
		}
	}
	endpoint := "https://generativelanguage.googleapis.com/v1beta/openai/chat/completions"
	for _, untrusted := range []string{
		"https://generativelanguage.googleapis.com/v1beta/models/gemini-4-neon:generateContent",
		"https://generativelanguage.googleapis.com.example.org/v1beta/openai/chat/completions",
		"http://generativelanguage.googleapis.com/v1beta/openai/chat/completions",
		"https://generativelanguage.googleapis.com:8443/v1beta/openai/chat/completions",
	} {
		if w := httpModelContextWindow(untrusted, "gemini-4-neon", HarnessTransportOpenAIChatCompletions, nil, false); w.Source != "conservative_default" {
			t.Fatalf("untrusted origin received metadata: %s %#v", untrusted, w)
		}
	}
	if w := httpModelContextWindow(endpoint, "gemini-4-neon", HarnessTransportOpenAIResponses, nil, false); w.Source != "conservative_default" {
		t.Fatalf("unsupported transport received metadata: %#v", w)
	}
	if w := httpModelContextWindow(endpoint, "gemini-3.7-flash", HarnessTransportOpenAIChatCompletions, nil, false); w.Source != "conservative_default" {
		t.Fatalf("unknown model received metadata: %#v", w)
	}
}

func TestOfficialOpenAIModelOutputMetadataAndOriginBinding(t *testing.T) {
	for _, transport := range []string{HarnessTransportOpenAIChatCompletions, HarnessTransportOpenAIResponses} {
		for _, model := range []string{"gpt-6-astra", "gpt-6.1-sol", "gpt-6-luna", "gpt-6.3-astra", "gpt-6.2-astra", "gpt-6.2-sol"} {
			w := httpModelContextWindow("https://api.openai.com/v1", model, transport, nil, false)
			if w.Validate() != nil || w.WindowTokens != 272_000 || w.DefaultOutputTokens != 16_384 || w.MaxOutputTokens != 128_000 || w.Source != "local_model_default" {
				t.Fatalf("metadata %s %s: %#v", transport, model, w)
			}
		}
	}
	for _, endpoint := range []string{"http://127.0.0.1:1234/v1/responses", "https://api.openai.com.example.org/v1/responses", "https://api.openai.com:8443/v1/responses", "https://api.openai.com/other/responses"} {
		if w := httpModelContextWindow(endpoint, "gpt-6-astra", HarnessTransportOpenAIResponses, nil, false); w.Source != "conservative_default" {
			t.Fatalf("untrusted origin received metadata: %s %#v", endpoint, w)
		}
	}
}
