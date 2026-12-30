package application

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/modelregistry"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/webevidence"
)

// Use saved provider definitions and the production request runtime: a stub
// which merges an identical key instead of reporting a collision misses this bug.
func TestDeepSeekMessagesSearchSavedThinking(t *testing.T) {
	for _, tc := range []struct {
		name, config string
		allowed      bool
		wantTopP     float64
	}{
		{"explicit_disabled", `{"request_body":{"thinking":{"type":"disabled"}}}`, true, 0},
		{"disabled_with_other_options", `{"request_body":{"thinking":{"type":"disabled"},"top_p":0.5},"request_headers":{"X-Search-Tag":"fixture"}}`, true, 0.5},
		{"enabled", `{"request_body":{"thinking":{"type":"enabled"}}}`, false, 0},
		{"disabled_with_extra_field", `{"request_body":{"thinking":{"type":"disabled","budget_tokens":256}}}`, false, 0},
		{"null", `{"request_body":{"thinking":null}}`, false, 0},
		{"scalar", `{"request_body":{"thinking":"disabled"}}`, false, 0},
		{"wrong_version_header", `{"request_body":{"thinking":{"type":"disabled"}},"request_headers":{"anthropic-version":"other"}}`, false, 0},
	} {
		for _, mode := range []string{modelregistry.ProviderSearchModeProviderNative, modelregistry.ProviderSearchModeAuto} {
			t.Run(mode+"/"+tc.name, func(t *testing.T) {
				d := testProviderSearchDefinition("deepseek-messages", mode)
				d.Transport = modelregistry.ProviderTransportAnthropicMessages
				d.EndpointURL = "https://api.deepseek.com/anthropic"
				d.Models, d.DefaultModel = []string{"deepseek-flash"}, "deepseek-flash"
				d.NativeWebSearchCapability = modelregistry.NativeWebSearchDeclaredUnverified
				d.AdvancedConfig = json.RawMessage(tc.config)
				registry, settings, credentials := testProviderSearchRegistry(t, d)
				requests := 0
				client := providerSearchHTTPClientForHost(t, "api.deepseek.com", func(r *http.Request) (*http.Response, error) {
					requests++
					if !tc.allowed {
						t.Fatal("invalid request customization reached the transport")
					}
					var body struct {
						TopP       float64 `json:"top_p"`
						Thinking   map[string]any
						ToolChoice json.RawMessage `json:"tool_choice"`
					}
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Fatal(err)
					}
					if body.TopP != tc.wantTopP || (tc.wantTopP != 0 && r.Header.Get("X-Search-Tag") != "fixture") {
						t.Fatalf("unrelated options were not preserved: top_p=%v, tag=%q", body.TopP, r.Header.Get("X-Search-Tag"))
					}
					if r.Method != http.MethodPost || r.URL.Path != "/anthropic/v1/messages" ||
						len(body.Thinking) != 1 || body.Thinking["type"] != "disabled" || body.ToolChoice != nil {
						t.Fatalf("unexpected Messages search request: %s %s thinking=%v tool_choice=%s", r.Method, r.URL.Path, body.Thinking, body.ToolChoice)
					}
					return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(
						`{"type":"message","role":"assistant","stop_reason":"end_turn","content":[{"type":"server_tool_use","id":"s1","name":"web_search","input":{"query":"release"}},{"type":"web_search_tool_result","tool_use_id":"s1","content":[{"type":"web_search_result","title":"Release","url":"https://docs.example.com/release"}]}]}`))}, nil
				})
				resolver, err := NewProviderSearchResolver(registry, settings, credentials, nil, client)
				if err != nil {
					t.Fatal(err)
				}
				ctx, route := t.Context(), webevidence.SearchRoute{ModelRoute: "code"}
				authority := webevidence.NetworkAuthority{Mode: "allowlist", AllowedTargets: []string{"docs.example.com"}}
				readiness := resolver.SearchReadiness(ctx, route, authority)
				selected, err := resolver.ResolveSearch(ctx, route, authority)
				if requests != 0 {
					t.Fatalf("readiness or selection issued %d requests", requests)
				}
				if !tc.allowed {
					if err == nil || selected.Provider != nil || readiness.DetailCode != webevidence.NativeSearchReasonRuntimeInvalid {
						t.Fatalf("invalid customization: readiness=%+v selected=%v err=%v", readiness, selected.Provider, err)
					}
					return
				}
				if err != nil || selected.Provider == nil || readiness.State != ProviderSearchStateProviderUnqualified {
					t.Fatalf("valid customization: readiness=%+v err=%v", readiness, err)
				}
				got, err := selected.Provider.Search(ctx, "release", 1, selected.ProviderAuthority)
				if err != nil || len(got) != 1 || got[0].URL != "https://docs.example.com/release" || requests != 1 {
					t.Fatalf("search: sources=%+v requests=%d err=%v", got, requests, err)
				}
			})
		}
	}
}
