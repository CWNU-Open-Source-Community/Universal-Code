package modelregistry

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

func TestModelCatalogLimitsSurviveSaveAndReachMappedRequests(t *testing.T) {
	var fetches atomic.Int32
	requests := make(chan map[string]any, 3)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch req.Method + " " + req.URL.Path {
		case "GET /v1/models":
			if fetches.Add(1) == 2 {
				fmt.Fprint(w, `{"data":[{"id":"wire","max_output_tokens":48000,"effort":{"supported":false}}]}`)
				return
			}
			fmt.Fprint(w, `{"data":[{"id":"wire","context_window":100000,"max_output_tokens":24000,"effort":{"supported_levels":["low","high"]}}]}`)
		case "POST /v1/chat/completions":
			var body map[string]any
			if err := json.NewDecoder(req.Body).Decode(&body); err != nil {
				t.Error(err)
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			requests <- body
			fmt.Fprint(w, `{"model":"wire","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":2,"completion_tokens":1,"total_tokens":3}}`)
		default:
			t.Errorf("unexpected request %s %s", req.Method, req.URL.Path)
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()
	d := validCustomDefinition(srv.URL + "/v1/chat/completions")
	discovery, err := DiscoverProviderModels(t.Context(), ModelDiscoveryOptions{ProviderID: d.ID, Transport: d.Transport, EndpointURL: d.EndpointURL})
	if err != nil || len(discovery.Models) != 1 || !slices.Equal(discovery.Models[0].ReasoningEfforts, []string{"low", "high"}) {
		t.Fatalf("discovery: %+v %v", discovery, err)
	}
	d.AdvancedConfig, err = json.Marshal(map[string]any{
		"model_mapping":        map[string]string{d.DefaultModel: "wire"},
		"model_catalog_limits": map[string]any{"endpoint_url": d.EndpointURL, "transport": d.Transport, "models": discovery.Models},
	})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := DecodeProviderDefinitionCollection(providerDefinitionSetting(t, d, 1))
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := newProviderRequestRuntime(saved.Providers[0], nil)
	if err != nil {
		t.Fatal(err)
	}
	if levels, found := runtime.ModelReasoningEfforts(d.EndpointURL, d.Transport, "wire"); !found || !slices.Equal(levels, []string{"low", "high"}) {
		t.Fatalf("saved effort declarations: %v, found=%t", levels, found)
	}
	provider, err := llm.NewOpenAICompatibleProvider(llm.OpenAICompatibleConfig{Name: d.ID, BaseURL: d.EndpointURL, Runtime: runtime, DefaultModel: d.DefaultModel, HTTPClient: srv.Client()})
	if err != nil {
		t.Fatal(err)
	}
	ref := llm.ModelRef{Provider: d.ID, Model: d.DefaultModel}
	router := llm.NewRouter(ref)
	router.RegisterProvider(provider)
	if got := router.ReasoningEfforts(ref); !slices.Equal(got, []string{"low", "high"}) {
		t.Fatalf("router lost mapped catalog efforts: %v", got)
	}
	for _, tc := range []struct{ requested, want int }{{0, 24000}, {128, 128}, {35000, 24000}} {
		request, err := router.PrepareModelRequest(ref, llm.ChatRequest{MaxTokens: tc.requested, Messages: []llm.Message{{Role: "user", Content: "hello"}}})
		if err != nil {
			t.Fatal(err)
		}
		window, ok := request.PreparedContextWindow()
		if !ok || window.Source != "provider_model_catalog" || window.WindowTokens != 100000 ||
			request.AllowsDefaultOutput() || request.PlannedOutputTokens(window) != tc.want {
			t.Fatalf("wrong plan %d: %+v", tc.requested, window)
		}
		if tc.requested == 128 {
			request.ReasoningEffort = "high"
		}
		if _, err := router.ChatModelRef(t.Context(), ref, request); err != nil {
			t.Fatal(err)
		}
		body := <-requests
		if body["model"] != "wire" || body["max_tokens"] != float64(tc.want) || body["model_catalog_limits"] != nil || body["reasoning_efforts"] != nil {
			t.Fatalf("wanted %d for %d: %+v", tc.want, tc.requested, body)
		}
		if effort, _ := body["reasoning_effort"].(string); effort != request.ReasoningEffort {
			t.Fatalf("wire effort = %q, want %q", effort, request.ReasoningEffort)
		}
	}
	if fetches.Load() != 1 {
		t.Fatalf("implicit catalog refresh: %d requests", fetches.Load())
	}

	// The configured route now returns a different output ceiling and
	// withdraws its original effort declaration. Both changes must reach HTTP.
	row, source, err := router.DetectModel(t.Context(), ref, false)
	if err != nil || source != "unsupported" || !router.SetDetectedModel(ref, row) {
		t.Fatalf("updated catalog: %+v, source=%q, err=%v", row, source, err)
	}
	request := llm.ChatRequest{Messages: []llm.Message{{Role: "user", Content: "hello"}}, ReasoningEffort: "high"}
	if _, err := router.ChatModelRef(t.Context(), ref, request); err == nil || len(requests) != 0 {
		t.Fatalf("withdrawn effort reached HTTP: %v", err)
	}
	request.ReasoningEffort = ""
	if _, err := router.ChatModelRef(t.Context(), ref, request); err != nil {
		t.Fatal(err)
	}
	if body := <-requests; body["model"] != "wire" || body["max_tokens"] != float64(48000) || body["reasoning_effort"] != nil || fetches.Load() != 2 {
		t.Fatalf("stale limits after explicit refresh: %+v, fetches=%d", body, fetches.Load())
	}
}

func TestModelCatalogLimitsSupportEffortOnlyAndBindToWireIdentity(t *testing.T) {
	d := validCustomDefinition("https://gateway.example/v1")
	d.AdvancedConfig = json.RawMessage(`{"model_mapping":{"acme-code":"wire"},"model_catalog_limits":{
		"endpoint_url":"https://gateway.example/v1","transport":"openai_chat_completions",
		"models":[{"id":"wire","reasoning_efforts":["medium","xhigh"]}]}}`)
	for _, tc := range []struct {
		endpoint, transport, model string
		found                      bool
	}{
		{d.EndpointURL, d.Transport, "wire", true},
		{d.EndpointURL, d.Transport, "acme-code", false},
		{"https://other.example/v1", d.Transport, "wire", false},
		{d.EndpointURL, ProviderTransportOpenAIResponses, "wire", false},
	} {
		current := d
		current.EndpointURL, current.Transport = tc.endpoint, tc.transport
		runtime, err := newProviderRequestRuntime(current, nil)
		if err != nil {
			t.Fatal(err)
		}
		levels, found := runtime.ModelReasoningEfforts(tc.endpoint, tc.transport, tc.model)
		if found != tc.found || (!found && levels != nil) {
			t.Fatalf("unexpected efforts for %+v: %v, found=%t", tc, levels, found)
		}
		if !found {
			continue
		}
		levels[0] = "changed"
		again, _ := runtime.ModelReasoningEfforts(tc.endpoint, tc.transport, tc.model)
		if !slices.Equal(again, []string{"medium", "xhigh"}) {
			t.Fatalf("efforts mutated: %v", again)
		}
		if in, out := runtime.ModelCatalogLimits(tc.endpoint, tc.transport, tc.model); in != 0 || out != 0 {
			t.Fatalf("efforts created input/output limits %d/%d", in, out)
		}
	}
}

func TestModelCatalogLimitsCapCustomPolicyAtKnownMaximumWithoutSnapshot(t *testing.T) {
	d := validCustomDefinition("https://api.deepseek.com/v1")
	d.AdvancedConfig = json.RawMessage(`{"model_mapping":{"acme-code":"deepseek-flash"},"model_context_windows":{
		"deepseek-flash":{"window_tokens":1000000,"default_output_tokens":500000,"max_output_tokens":600000}}}`)
	runtime, err := newProviderRequestRuntime(d, nil)
	if err != nil {
		t.Fatal(err)
	}
	provider, err := llm.NewOpenAICompatibleProvider(llm.OpenAICompatibleConfig{Name: d.ID, BaseURL: d.EndpointURL, Runtime: runtime, DefaultModel: d.DefaultModel})
	if err != nil {
		t.Fatal(err)
	}
	w := provider.ModelContextWindow(d.DefaultModel)
	if w.Source != "operator_model_policy" || w.DefaultOutputTokens != 393216 || w.MaxOutputTokens != 393216 {
		t.Fatalf("unbounded manual limit: %+v", w)
	}
}

func TestModelCatalogLimitsRetainIndependentContextAndExplicitRejection(t *testing.T) {
	d := validCustomDefinition("https://api.openai.com/v1")
	d.AdvancedConfig = json.RawMessage(`{"model_mapping":{"acme-code":"gpt-6-astra"},"model_catalog_limits":{
		"endpoint_url":"https://api.openai.com/v1","transport":"openai_chat_completions",
		"models":[{"id":"gpt-6-astra","reasoning_efforts":[]},{"id":"acme-fast","input_token_limit":16384}]}}`)
	saved, err := DecodeProviderDefinitionCollection(providerDefinitionSetting(t, d, 1))
	if err != nil {
		t.Fatal(err)
	}
	runtime, err := newProviderRequestRuntime(saved.Providers[0], nil)
	if err != nil {
		t.Fatal(err)
	}
	if levels, found := runtime.ModelReasoningEfforts(d.EndpointURL, d.Transport, "gpt-6-astra"); !found || levels == nil || len(levels) != 0 {
		t.Fatalf("explicit rejection lost: %v, found=%t", levels, found)
	}
	if levels, found := runtime.ModelReasoningEfforts(d.EndpointURL, d.Transport, "acme-fast"); found || levels != nil {
		t.Fatalf("unknown effort became an explicit rejection: %v, found=%t", levels, found)
	}
	provider, err := llm.NewOpenAICompatibleProvider(llm.OpenAICompatibleConfig{Name: d.ID, BaseURL: d.EndpointURL, Runtime: runtime, DefaultModel: d.DefaultModel})
	if err != nil {
		t.Fatal(err)
	}
	ref := llm.ModelRef{Provider: d.ID, Model: d.DefaultModel}
	router := llm.NewRouter(ref)
	router.RegisterProvider(provider)
	if got := router.ReasoningEfforts(ref); len(got) != 0 {
		t.Fatalf("explicit rejection did not suppress known defaults: %v", got)
	}
	w := provider.ModelContextWindow("acme-fast")
	if w.WindowTokens != 16384 || w.MaxOutputTokens != llm.DefaultContextMaxOutput || (llm.ChatRequest{}).OptionalOutputTokens(w) != 0 {
		t.Fatalf("context-only metadata became an output limit: %+v", w)
	}
}

func TestModelCatalogLimitsRequireSameEndpointTransportAndWireModel(t *testing.T) {
	d := validCustomDefinition("https://gateway.example/v1")
	d.AdvancedConfig = json.RawMessage(`{"model_mapping":{"acme-code":"wire"},"model_catalog_limits":{
		"endpoint_url":"https://gateway.example/v1","transport":"openai_chat_completions",
		"models":[{"id":"wire","output_token_limit":256,"reasoning_efforts":["high"]},{"id":"acme-code","output_token_limit":16384}]}}`)
	for _, tc := range []struct {
		endpoint, transport, adapter, model string
		want                                int
	}{
		{d.EndpointURL, d.Transport, d.EndpointURL, "acme-code", 256},
		{d.EndpointURL, d.Transport, d.EndpointURL, "acme-fast", 0},
		{d.EndpointURL, d.Transport, "https://other.example/v1", "acme-code", 0},
		{"https://other.example/v1", d.Transport, "https://other.example/v1", "acme-code", 0},
		{d.EndpointURL, ProviderTransportOpenAIResponses, d.EndpointURL, "acme-code", 0},
	} {
		current := d
		current.EndpointURL, current.Transport = tc.endpoint, tc.transport
		runtime, err := newProviderRequestRuntime(current, nil)
		if err != nil {
			t.Fatal(err)
		}
		provider, err := llm.NewOpenAICompatibleProvider(llm.OpenAICompatibleConfig{Name: d.ID, BaseURL: tc.adapter, Runtime: runtime, DefaultModel: d.DefaultModel})
		if err != nil {
			t.Fatal(err)
		}
		w := provider.ModelContextWindow(tc.model)
		ref := llm.ModelRef{Provider: d.ID, Model: tc.model}
		router := llm.NewRouter(ref)
		router.RegisterProvider(provider)
		if got := router.ReasoningEfforts(ref); (tc.want > 0 && !slices.Equal(got, []string{"high"})) || (tc.want == 0 && len(got) > 0) {
			t.Errorf("binding %+v: efforts %v", tc, got)
		}
		if got := (llm.ChatRequest{}).OptionalOutputTokens(w); got != tc.want || w.WindowTokens != llm.DefaultContextWindowTokens {
			t.Errorf("binding %+v: output %d, window %+v", tc, got, w)
		}
	}
}

func TestModelCatalogLimitsRespectLowerOfOperatorAndProvider(t *testing.T) {
	for _, tc := range []struct{ catalog, wantDefault, wantMax int }{{512, 512, 512}, {16000, 8000, 16000}, {64000, 8000, 32000}} {
		d := validCustomDefinition("https://gateway.example/v1")
		d.AdvancedConfig = json.RawMessage(fmt.Sprintf(`{
		  "model_context_windows":{"acme-code":{"window_tokens":100000,"default_output_tokens":8000,"max_output_tokens":32000}},
		  "model_catalog_limits":{"endpoint_url":"https://gateway.example/v1","transport":"openai_chat_completions",
		    "models":[{"id":"acme-code","input_token_limit":200000,"output_token_limit":%d}]}}`, tc.catalog))
		runtime, err := newProviderRequestRuntime(d, nil)
		if err != nil {
			t.Fatal(err)
		}
		provider, err := llm.NewOpenAICompatibleProvider(llm.OpenAICompatibleConfig{Name: d.ID, BaseURL: d.EndpointURL, Runtime: runtime, DefaultModel: d.DefaultModel})
		if err != nil {
			t.Fatal(err)
		}
		w := provider.ModelContextWindow(d.DefaultModel)
		req := llm.ChatRequest{Tools: []llm.ToolSpec{{Name: "write"}}}
		if w.Source != "operator_model_policy" || w.WindowTokens != 100000 || w.MaxOutputTokens != tc.wantMax || req.PlannedOutputTokens(w) != tc.wantDefault {
			t.Errorf("catalog=%d, window %+v", tc.catalog, w)
		}
	}
}

func TestModelCatalogLimitsRejectInvalidSnapshots(t *testing.T) {
	for _, entries := range []string{
		`[]`, `null`, `[{"id":"x"}]`, `[{"id":"x","output_token_limit":"500"}]`,
		`[{"id":"x","output_token_limit":0}]`, `[{"id":"x","output_token_limit":1.5}]`, `[{"id":"x","output_token_limit":1000001}]`,
		`[{"id":"x","input_token_limit":2097153,"output_token_limit":1024}]`, `[{"id":"x","output_token_limit":1,"unknown":1}]`,
		`[{"id":"x","output_token_limit":1},{"id":"x","output_token_limit":2}]`,
		`[{"id":"x","reasoning_efforts":null}]`, `[{"id":"x","reasoning_efforts":[""]}]`,
		`[{"id":"x","reasoning_efforts":["low","low"]}]`, `[{"id":"x","reasoning_efforts":["high","future"]}]`,
	} {
		raw := json.RawMessage(`{"model_catalog_limits":{"endpoint_url":"https://gateway.example/v1","transport":"openai_chat_completions","models":` + entries + `}}`)
		if _, err := ValidateAndNormalizeProviderAdvancedConfig(raw, "acme-models"); err == nil {
			t.Errorf("accepted %s", entries)
		}
	}
}
