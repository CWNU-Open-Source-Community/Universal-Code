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

// Exercise the same route resolver, credential binding and search call used by the
// workbench. DNS and HTTP are fixtures; no endpoint, API key or balance is required.
func TestDeepSeekMessagesHostedSearchUsesMappedModelAndOfficialRoute(t *testing.T) {
	for _, mode := range []string{modelregistry.ProviderSearchModeProviderNative, modelregistry.ProviderSearchModeAuto} {
		t.Run(mode, func(t *testing.T) {
			definition := testProviderSearchDefinition("deepseek-msgs", mode)
			definition.Transport = modelregistry.ProviderTransportAnthropicMessages
			definition.EndpointURL = "https://api.deepseek.com/anthropic"
			definition.NativeWebSearchCapability = modelregistry.NativeWebSearchDeclaredUnverified
			definition.AdvancedConfig = json.RawMessage(`{"model_mapping":{"model-a":"deepseek-flash"}}`)
			registry, settings, credentials := testProviderSearchRegistry(t, definition)
			calls := 0
			client := providerSearchHTTPClientForHost(t, "api.deepseek.com", func(r *http.Request) (*http.Response, error) {
				calls++
				var body struct {
					Model    string
					Stream   bool
					Thinking struct{ Type string }
					Tools    []struct {
						Type, Name string
						MaxUses    int `json:"max_uses"`
					}
					Messages []struct{ Role, Content string }
				}
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Fatal(err)
				}
				if r.Method != "POST" || r.URL.String() != "https://api.deepseek.com/anthropic/v1/messages" ||
					body.Model != "deepseek-flash" || body.Stream || body.Thinking.Type != "disabled" ||
					len(body.Tools) != 1 || body.Tools[0].Name != "web_search" || body.Tools[0].Type != "web_search_20250305" || body.Tools[0].MaxUses < 1 ||
					len(body.Messages) != 1 || body.Messages[0].Role != "user" || !strings.Contains(body.Messages[0].Content, "release date") ||
					r.Header.Get("x-api-key") == "" {
					t.Fatal("incorrect hosted route or body")
				}
				return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(
					`{"type":"message","role":"assistant","stop_reason":"end_turn","content":[{"type":"server_tool_use","id":"s1","name":"web_search","input":{"query":"release date"}},{"type":"web_search_tool_result","tool_use_id":"s1","content":[{"type":"web_search_result","title":"Public release","url":"https://docs.example.com/release","snippet":"Published by the supplier","encrypted_content":"opaque-not-a-snippet"}]},{"type":"text","text":"https://unrelated.example.com"}]}`))}, nil
			})
			resolver, err := NewProviderSearchResolver(registry, settings, credentials, nil, client)
			if err != nil {
				t.Fatal(err)
			}
			authority := webevidence.NetworkAuthority{Mode: "allowlist", AllowedTargets: []string{"docs.example.com"}}
			selected, err := resolver.ResolveSearch(t.Context(), webevidence.SearchRoute{ModelRoute: "code"}, authority)
			if err != nil || calls != 0 {
				t.Fatalf("local declaration calls=%d err=%v", calls, err)
			}
			native := selected.Provider.(webevidence.NativeSearchProvider)
			if s := native.QualificationSnapshot(t.Context(), selected.ProviderAuthority); s.Status != webevidence.SearchQualificationUnqualified || calls != 0 {
				t.Fatalf("unexpected cold qualification: %+v calls=%d", s, calls)
			}
			for _, filter := range []webevidence.SearchRequest{{Query: "release date", Limit: 1, AllowedDomains: []string{"example.com"}}, {Query: "release date", Limit: 1, BlockedDomains: []string{"example.com"}}} {
				if _, err := selected.Provider.(webevidence.FilteredSearchProvider).SearchFiltered(t.Context(), filter, selected.ProviderAuthority); err == nil || calls != 0 {
					t.Fatalf("unverified filter must not be sent: calls=%d err=%v", calls, err)
				}
			}
			got, err := native.Search(t.Context(), "release date", 1, selected.ProviderAuthority)
			if err != nil || len(got) != 1 || got[0].URL != "https://docs.example.com/release" || got[0].Snippet != "Published by the supplier" || calls != 1 {
				t.Fatalf("search got=%#v calls=%d err=%v", got, calls, err)
			}
			if state := native.QualificationSnapshot(t.Context(), selected.ProviderAuthority); state.Status != webevidence.SearchQualificationReady || calls != 1 {
				t.Fatalf("expected exactly one hosted search: %+v calls=%d", state, calls)
			}
		})
	}
}

func TestDeepSeekMessagesSearchDoesNotFallBackOrAcceptProse(t *testing.T) {
	for _, tc := range []struct {
		name, model, reply string
		ready              bool
		calls, status      int
	}{
		{"unknown_mapped_model", "future-model", "", false, 0, 0},
		{"payment_required_is_not_retried", "deepseek-flash", `{"error":{"type":"insufficient_balance"}}`, true, 1, http.StatusPaymentRequired},
		{"plain_text_answer", "deepseek-v4-pro", `{"type":"message","role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":"See https://docs.example.com/"}]}`, true, 1, http.StatusOK},
		{"incomplete_turn_is_not_reissued", "deepseek-v4-flash-vision-exp", `{"type":"message","role":"assistant","stop_reason":"pause_turn","content":[{"type":"server_tool_use","id":"s1","name":"web_search","input":{"query":"release"}}]}`, true, 1, http.StatusOK},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := testProviderSearchDefinition("messages", modelregistry.ProviderSearchModeProviderNative)
			d.Transport = modelregistry.ProviderTransportAnthropicMessages
			d.EndpointURL = "https://api.deepseek.com/anthropic/v1/messages"
			d.NativeWebSearchCapability = modelregistry.NativeWebSearchDeclaredUnverified
			d.Models = []string{tc.model}
			d.DefaultModel = tc.model
			registry, settings, credentials := testProviderSearchRegistry(t, d)
			calls := 0
			client := providerSearchHTTPClientForHost(t, "api.deepseek.com", func(r *http.Request) (*http.Response, error) {
				calls++
				if r.URL.Path != "/anthropic/v1/messages" {
					t.Fatalf("unexpected endpoint %q", r.URL.Path)
				}
				return &http.Response{StatusCode: tc.status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(tc.reply))}, nil
			})
			resolver, err := NewProviderSearchResolver(registry, settings, credentials, nil, client)
			if err != nil {
				t.Fatal(err)
			}
			selected, err := resolver.ResolveSearch(t.Context(), webevidence.SearchRoute{ModelRoute: "code"}, webevidence.NetworkAuthority{Mode: "allowlist", AllowedTargets: []string{"docs.example.com"}})
			if !tc.ready {
				if err == nil || calls != 0 {
					t.Fatalf("unknown model reached search: calls=%d err=%v", calls, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if got, err := selected.Provider.Search(t.Context(), "release", 2, selected.ProviderAuthority); err == nil || len(got) != 0 || calls != tc.calls {
				t.Fatalf("results=%#v calls=%d err=%v", got, calls, err)
			}
		})
	}
}
