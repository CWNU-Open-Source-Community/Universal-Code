package llm

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestEffortValidationRequiresMatchingFieldAndExplicitValues(t *testing.T) {
	for _, tc := range []struct {
		body string
		want []string
	}{
		{`{"error":{"param":"reasoning_effort","message":"Unsupported value: 'x'. Supported values are: 'low', 'high', and 'max'."}}`, []string{"low", "high", "max"}},
		{`{"error":{"param":"reasoning_effort","allowed_values":["medium"]}}`, []string{"medium"}},
		{`{"error":{"param":"reasoning_effort","code":"unknown_parameter"}}`, []string{}},
		{`{"error":{"param":"effort","code":"unknown_parameter"}}`, nil},
		{`{"error":{"param":"speed","message":"for 'reasoning_effort'. Supported values are: 'low'."}}`, nil},
		{`{"error":{"message":"Supported values: 'medium'"}}`, nil},
		{`{"error":{"param":"reasoning_effort","supported_values":["low","low"]}}`, nil},
		{`{"error":{"param":"reasoning_effort","allowed_values":["low","the upstream key"]}}`, nil},
		{`{"error":{"param":"reasoning_effort","allowed_values":[]}}`, nil},
		{`{"error":{"param":"reasoning_effort","message":"this configured model has low latency"}}`, nil},
		{`{"error":{"param":"reasoning_effort","message":"this configured model has low latency"}} trailing`, nil},
	} {
		if got := effortValidation([]byte(tc.body), "reasoning_effort"); !slices.Equal(got, tc.want) || (got == nil) != (tc.want == nil) {
			t.Errorf("%s returned %#v want %#v", tc.body, got, tc.want)
		}
	}
}

func TestBoundEffortDetectionDoesNotGuessFromSuccess(t *testing.T) {
	for _, adapter := range []string{"chat", "responses", "messages"} {
		t.Run(adapter, func(t *testing.T) {
			const model = "fixture-model"
			ref := ModelRef{Provider: "test", Model: model}
			router := NewRouter(ref)
			requests := 0
			client := &http.Client{Transport: metadataTestTransport(func(req *http.Request) (*http.Response, error) {
				requests++
				w := httptest.NewRecorder()
				if req.Header.Get("Authorization") != "Bearer fixture-only" {
					t.Error("missing client binding")
				}
				if req.Method == http.MethodGet {
					if req.URL.Path != "/v1/models" {
						t.Error("unexpected catalog path")
					}
					switch requests {
					case 1:
						fmt.Fprint(w, `{"data":[{"id":"fixture-model","supported_reasoning_efforts":["medium","high"]}]}`)
					case 2:
						fmt.Fprint(w, `{"data":[{"id":"fixture-model","effort":{"supported":false}}]}`)
					case 3:
						w.WriteHeader(404)
					default:
						t.Error("unexpected catalog request")
					}
					return w.Result(), nil
				}
				body, err := io.ReadAll(req.Body)
				if err != nil {
					t.Fatal(err)
				}
				var params map[string]any
				if json.Unmarshal(body, &params) != nil || params["model"] != model || params["tools"] != nil ||
					params["stream"] != true || req.Header.Get("Accept") != "text/event-stream" {
					t.Error("invalid probe")
				}
				field := "reasoning_effort"
				switch adapter {
				case "chat":
					if params["max_completion_tokens"] != float64(1) || params["max_tokens"] != nil || params[field] != "__check_effort__" {
						t.Error("incorrect chat probe")
					}
				case "responses":
					field = "reasoning.effort"
					if params["max_output_tokens"] != float64(16) || !strings.Contains(string(body), `"reasoning":{"effort":"__check_effort__"}`) {
						t.Error("incorrect responses probe")
					}
				case "messages":
					field = "output_config.effort"
					if params["max_tokens"] != float64(1) || req.Header.Get("anthropic-version") != AnthropicVersion || !strings.Contains(string(body), `"output_config":{"effort":"__check_effort__"}`) {
						t.Error("incorrect messages probe")
					}
				}
				switch requests {
				case 4:
					fmt.Fprint(w, `{"reasoning_efforts":["low","high"]}`)
				case 5:
					w.WriteHeader(422)
					fmt.Fprintf(w, `{"error":{"param":%q,"allowed_values":["low","high"]}}`, field)
				case 6:
					w.Header().Set("Location", "https://elsewhere.invalid")
					w.WriteHeader(307)
				default:
					t.Error("probe retried or followed a redirect")
				}
				return w.Result(), nil
			})}
			var p Provider
			var err error
			switch adapter {
			case "chat":
				p, err = NewOpenAICompatibleProvider(OpenAICompatibleConfig{Name: ref.Provider, BaseURL: "https://api.openai.com", DefaultModel: model, APIKey: "fixture-only", HTTPClient: client})
			case "responses":
				p, err = NewOpenAIResponsesProvider(OpenAIResponsesConfig{Name: ref.Provider, BaseURL: "https://gateway.invalid/v1", DefaultModel: model, APIKey: "fixture-only", HTTPClient: client})
			case "messages":
				p, err = NewAnthropicCompatibleProvider(AnthropicCompatibleConfig{Name: ref.Provider, BaseURL: "https://gateway.invalid", DefaultModel: model, APIKey: "fixture-only", HTTPClient: client})
			}
			if err != nil {
				t.Fatal(err)
			}
			router.RegisterProvider(p)
			if !router.SupportsReasoningDiscovery(ref) || requests != 0 {
				t.Fatal("advertising discovery made a request or omitted a supported adapter")
			}
			for i, want := range []string{"catalog", "unsupported", "unknown", "unknown", "probe", ""} {
				row, source, err := router.DetectModel(t.Context(), ref, i >= 3)
				if (err != nil) != (i == 5) || source != want || requests != i+1 || (i == 4 && !slices.Equal(row.ReasoningEfforts, []string{"low", "high"})) {
					t.Errorf("step %d source=%q result=%v count=%d err=%v", i, source, row, requests, err)
				}
			}
		})
	}
}

func TestDiscoveryRetractsSelectedEffortBeforeDispatch(t *testing.T) {
	calls := 0
	ref := ModelRef{Provider: "test", Model: "fixture-model"}
	client := &http.Client{Transport: metadataTestTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		return nil, errors.New("unexpected network request")
	})}
	p, err := NewOpenAICompatibleProvider(OpenAICompatibleConfig{Name: ref.Provider, BaseURL: "https://test.invalid/v1", APIKey: "fixture-only", HTTPClient: client})
	if err != nil {
		t.Fatal(err)
	}
	r := NewRouter(ref)
	r.RegisterProvider(p)
	set := func(level string) {
		t.Helper()
		if !r.SetDetectedModel(ref, CatalogModel{ID: ref.Model, ReasoningEfforts: []string{level}}) {
			t.Fatal("unsupported binding")
		}
	}
	set("high")
	planned, err := r.PrepareModelRequest(ref, ChatRequest{ReasoningEffort: "high"})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.ValidatePreparedRequest(ref, planned); err != nil {
		t.Fatal(err)
	}
	// The registry can publish a newer observation while a reservation is open.
	set("low")
	if err := r.ValidatePreparedRequest(ref, planned); !errors.Is(err, ErrPreparedRequestChanged) {
		t.Errorf("preflight: %v", err)
	}
	if _, err := r.ChatModelRef(t.Context(), ref, planned); !errors.Is(err, ErrPreparedRequestChanged) {
		t.Errorf("non-streaming: %v", err)
	}
	if _, err := r.StreamChatModelRef(t.Context(), ref, planned); !errors.Is(err, ErrPreparedRequestChanged) {
		t.Errorf("streaming: %v", err)
	}
	if calls != 0 {
		t.Fatal("retracted effort reached wire")
	}
}
