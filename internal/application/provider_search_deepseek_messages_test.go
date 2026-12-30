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

// The configured SearXNG and model transports each have their own counter; no
// live endpoint is used even when the old implementation probes the model.
type messagesAutoFixture struct {
	resolver                *ProviderSearchResolver
	service                 *webevidence.Service
	modelCalls, searchCalls int
}

func newMessagesAutoFixture(t *testing.T) *messagesAutoFixture {
	t.Helper()
	f := &messagesAutoFixture{}
	d := testProviderSearchDefinition("deepseek-msgs", modelregistry.ProviderSearchModeAuto)
	d.Transport = modelregistry.ProviderTransportAnthropicMessages
	d.EndpointURL = "https://api.deepseek.com/anthropic"
	d.NativeWebSearchCapability = modelregistry.NativeWebSearchDeclaredUnverified
	d.AdvancedConfig = json.RawMessage(`{"model_mapping":{"model-a":"deepseek-flash"}}`)
	registry, settings, credentials := testProviderSearchRegistry(t, d)
	modelClient := providerSearchHTTPClientForHost(t, "api.deepseek.com", func(*http.Request) (*http.Response, error) {
		f.modelCalls++
		return &http.Response{StatusCode: http.StatusPaymentRequired, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"error":{"type":"insufficient_balance"}}`))}, nil
	})
	fallback, err := webevidence.NewSearXNGProvider(providerSearchHTTPClientForHost(t, "search.example.com", func(r *http.Request) (*http.Response, error) {
		f.searchCalls++
		if r.Method != "GET" || r.URL.Path != "/search" || r.URL.Query().Get("q") != "first user query" || r.Header.Get("x-api-key") != "" || r.Header.Get("Authorization") != "" {
			t.Fatalf("unexpected SearXNG request: %s %s", r.Method, r.URL)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(`{"results":[{"title":"Result","url":"https://docs.example.com/item","content":"excerpt"}]}`))}, nil
	}), "https://search.example.com/search")
	if err != nil {
		t.Fatal(err)
	}
	f.resolver, err = NewProviderSearchResolver(registry, settings, credentials, fallback, modelClient)
	if err != nil {
		t.Fatal(err)
	}
	f.service = webevidence.NewService(nil, nil, nil).WithSearchProviderResolver(f.resolver)
	return f
}

func TestDeepSeekMessagesAutoWithSearXNGColdFingerprintIsLocal(t *testing.T) {
	f := newMessagesAutoFixture(t)
	ctx := t.Context()
	route := webevidence.SearchRoute{ModelRoute: "code"}
	authority := webevidence.NetworkAuthority{Mode: "allowlist", AllowedTargets: []string{"search.example.com"}}
	scope := webevidence.ExecutionScope{RunID: "run-msg", MissionID: "mission-msg", ModelRoute: route.ModelRoute, Authority: authority}
	for range 2 {
		if fp := f.service.SearchProviderFingerprintForScope(ctx, scope); len(fp) != 64 || f.modelCalls != 0 || f.searchCalls != 0 {
			t.Fatalf("cold tool fingerprint=%q model=%d SearXNG=%d", fp, f.modelCalls, f.searchCalls)
		}
		if state := f.resolver.SearchReadiness(ctx, route, authority); !state.RuntimeReady || state.RequiredTarget != "search.example.com" {
			t.Fatalf("advertised readiness=%+v", state)
		}
	}
	selected, err := f.resolver.ResolveSearch(ctx, route, authority)
	if err != nil || selected.Backend != "searxng" || selected.ProviderAuthorityIndependent || f.modelCalls != 0 || f.searchCalls != 0 {
		t.Fatalf("selection=%+v model=%d SearXNG=%d err=%v", selected, f.modelCalls, f.searchCalls, err)
	}
	got, err := selected.Provider.Search(ctx, "first user query", 1, authority)
	if err != nil || len(got) != 1 || got[0].Snippet != "excerpt" || f.searchCalls != 1 || f.modelCalls != 0 {
		t.Fatalf("got=%+v model=%d SearXNG=%d err=%v", got, f.modelCalls, f.searchCalls, err)
	}
	scope.Authority = webevidence.NetworkAuthority{Mode: "disabled"}
	if fp := f.service.SearchProviderFingerprintForScope(ctx, scope); fp != "" {
		t.Fatalf("exposed fallback without authority: %s", fp)
	}
	if state := f.resolver.SearchReadiness(ctx, route, scope.Authority); state.State != ProviderSearchStateNetworkDisabled || state.RequiredTarget != "search.example.com" || f.modelCalls != 0 || f.searchCalls != 1 {
		t.Fatalf("disabled readiness=%+v model=%d SearXNG=%d", state, f.modelCalls, f.searchCalls)
	}
}
