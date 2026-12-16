package llm

import (
	"reflect"
	"testing"
)

func TestModelCatalogOutputLimitsAreIndependentOfContext(t *testing.T) {
	models, _, _, err := parseModelCatalogPage([]byte(`{"data":[
		{"id":"deepseek-flash","name":"DeepSeek Flash","context_window":1048576,"max_output_tokens":393216},
		{"id":"anthropic","max_input_tokens":200000,"max_tokens":64000},
		{"id":"gateway","input_token_limit":32768,"output_token_limit":512,"max_tokens":16384},
		{"id":"router","context_length":131072,"top_provider":{"max_completion_tokens":8192}},
		{"id":"chat","max_completion_tokens":2000},
		{"id":"context-only","context_window":65536},
		{"id":"invalid","max_input_tokens":2097153,"max_output_tokens":1000001,"max_completion_tokens":-2,"max_tokens":0},
		{"id":"malformed","max_input_tokens":1.5,"max_output_tokens":"64000","max_completion_tokens":false,"top_provider":[]},
		{"id":"partial","max_input_tokens":999999999999999999999999,"max_output_tokens":null,"output_token_limit":64}
	]}`), false, "")
	want := []CatalogModel{
		{ID: "deepseek-flash", DisplayName: "DeepSeek Flash", InputTokenLimit: 1048576, OutputTokenLimit: 393216},
		{ID: "anthropic", InputTokenLimit: 200000, OutputTokenLimit: 64000},
		{ID: "gateway", InputTokenLimit: 32768, OutputTokenLimit: 512},
		{ID: "router", InputTokenLimit: 131072, OutputTokenLimit: 8192},
		{ID: "chat", OutputTokenLimit: 2000},
		{ID: "context-only", InputTokenLimit: 65536},
		{ID: "invalid"}, {ID: "malformed"}, {ID: "partial", OutputTokenLimit: 64},
	}
	if err != nil || !reflect.DeepEqual(models, want) {
		t.Fatalf("catalog limits: %+v, %v", models, err)
	}
}

func TestModelCatalogRecognizesOnlyExplicitReasoningEfforts(t *testing.T) {
	models, _, _, err := parseModelCatalogPage([]byte(`{"data":[
		{"id":"flash","effort":{"supported_levels":["low","high","max"],"default_level":"high"}},
		{"id":"gateway","supported_reasoning_efforts":["xhigh","none","minimal","xhigh","not-an-effort",""]},
		{"id":"structured","supported_reasoning_efforts":[{"effort":"low","supported":false},{"effort":"high","description":"detail"},{"effort":"max"}]},
		{"id":"disabled-effort","effort":{"supported":false,"supported_levels":["high"]}},
		{"id":"custom","reasoning_efforts":["medium","high"]},
		{"id":"claude","capabilities":{"effort":{"supported":true,"low":{"supported":true},"medium":{"supported":false},"max":{"supported":true}}}},
		{"id":"disabled","reasoning_efforts":["high"],"capabilities":{"effort":{"supported":false,"high":{"supported":true}}}},
		{"id":"unknown","effort":{"supported_levels":[]},"capabilities":{"effort":{"supported":null,"high":{"supported":true}}}},
		{"id":"generic","capabilities":{"effort":{"supported":true}},"supported_parameters":["reasoning_effort"]},
		{"id":"invalid","effort":"low","reasoning_efforts":[0,true,null,"HIGH"," high"],"max_output_tokens":512}
	]}`), false, "")
	want := []CatalogModel{
		{ID: "flash", ReasoningEfforts: []string{"low", "high", "max"}},
		{ID: "gateway", ReasoningEfforts: []string{"xhigh", "none", "minimal"}},
		{ID: "structured", ReasoningEfforts: []string{"high", "max"}},
		{ID: "disabled-effort", ReasoningEfforts: []string{}},
		{ID: "custom", ReasoningEfforts: []string{"medium", "high"}},
		{ID: "claude", ReasoningEfforts: []string{"low", "max"}},
		{ID: "disabled", ReasoningEfforts: []string{}}, {ID: "unknown"}, {ID: "generic"}, {ID: "invalid", OutputTokenLimit: 512},
	}
	if err != nil || !reflect.DeepEqual(models, want) {
		t.Fatalf("unexpected catalog efforts: %+v, %v", models, err)
	}
}

func TestModelCatalogSuppressesCredentialEcho(t *testing.T) {
	const secret = "short-ordinary-key"
	models, _, _, err := parseModelCatalogPage([]byte(`{"data":[{"id":"short-ordinary-key"},{"id":"valid-model","display_name":"contains short-ordinary-key"}]}`), false, secret)
	if err != nil || len(models) != 1 || models[0].ID != "valid-model" || models[0].DisplayName != "" {
		t.Fatalf("key echo not suppressed: %#v %v", models, err)
	}
}

func TestModelCatalogGoogleCapacitiesStaySeparate(t *testing.T) {
	models, next, more, err := parseModelCatalogPage([]byte(`{"models":[{"name":"models/gemini-test","inputTokenLimit":1048576,"outputTokenLimit":65536,"supportedGenerationMethods":["generateContent"]},{"name":"models/embedding","supportedGenerationMethods":["embedContent"]}],"nextPageToken":"opaque-cursor"}`), true, "")
	if err != nil || len(models) != 1 || models[0].ID != "gemini-test" || models[0].InputTokenLimit != 1048576 || models[0].OutputTokenLimit != 65536 || next != "opaque-cursor" || !more {
		t.Fatalf("Google model info: %#v %q %v %v", models, next, more, err)
	}
}

func TestCatalogGenerationTransport(t *testing.T) {
	for _, tc := range []struct {
		endpoints string
		want      string
	}{
		{`["openai-response"]`, HarnessTransportOpenAIResponses},
		{`["openai-response-compact","openai-alpha-search","openai-response"]`, HarnessTransportOpenAIResponses},
		{`["openai-response-compact","openai-alpha-search"]`, ""},
		{`["openai-response","openai"]`, ""},
		{`["openai-response","unrecognized"]`, ""},
		{`[{"type":"openai-response"}]`, ""},
		{`"openai-response"`, ""},
		{`[]`, ""},
		{`null`, ""},
	} {
		data := []byte(`{"data":[{"id":"sample","supported_endpoint_types":` + tc.endpoints + `}]}`)
		models, _, _, err := parseModelCatalogPage(data, false, "")
		if err != nil || len(models) != 1 || models[0].ExclusiveTransport != tc.want || models[0].ValidDetection() {
			t.Errorf("%s: models=%v err=%v", tc.endpoints, models, err)
		}
	}
}
