package webevidence

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
)

func TestAnthropicSearchLedgerRejectsDuplicatePendingToolUseID(t *testing.T) {
	ledger := newAnthropicSearchLedger(3, true)
	response := anthropicSearchResponse{Content: []json.RawMessage{
		json.RawMessage(`{"type":"server_tool_use","id":"srvtoolu_same","name":"web_search","input":{"query":"one"}}`),
		json.RawMessage(`{"type":"server_tool_use","id":"srvtoolu_same","name":"web_search","input":{"query":"two"}}`),
	}}
	err := ledger.consume(response)
	var qualification *NativeSearchQualificationError
	if !errors.As(err, &qualification) || qualification.Reason != NativeSearchReasonResponseInvalid {
		t.Fatalf("duplicate pending id err=%v qualification=%#v", err, qualification)
	}
}

func TestAnthropicSearchProviderReplaysPauseAndKeepsOnlyPairedResults(t *testing.T) {
	runtime := newResponsesSearchRuntimeStub("anthropic-credential")
	requests := 0
	client := responsesSearchTestClient(t, func(request *http.Request) (*http.Response, error) {
		requests++
		var body struct {
			Messages []json.RawMessage `json:"messages"`
			Tools    []map[string]any  `json:"tools"`
		}
		if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if len(body.Tools) != 1 || body.Tools[0]["type"] != anthropicSearchToolType {
			t.Fatalf("missing Anthropic search tool: %#v", body.Tools)
		}
		allowed, _ := body.Tools[0]["allowed_domains"].([]any)
		if len(allowed) != 1 || allowed[0] != "example.com" {
			t.Fatalf("domain filter not sent: %#v", body.Tools[0])
		}
		headers := http.Header{"Content-Type": []string{"application/json"}}
		if requests == 1 {
			return webResponse(200, headers, `{"type":"message","role":"assistant","stop_reason":"pause_turn","content":[{"type":"server_tool_use","id":"srvtoolu_1","name":"web_search","input":{"query":"release"}}]}`), nil
		}
		if len(body.Messages) != 2 {
			t.Fatalf("paused assistant content not replayed: %#v", body.Messages)
		}
		return webResponse(200, headers, `{"type":"message","role":"assistant","stop_reason":"end_turn","content":[{"type":"web_search_tool_result","tool_use_id":"srvtoolu_1","content":[{"type":"web_search_result","url":"https://docs.example.com/release","title":"Release","encrypted_content":"opaque"}]},{"type":"text","text":"invented https://evil.example.net/","citations":[{"type":"web_search_result_location","url":"https://docs.example.com/release","title":"Official","cited_text":"released today"}]}]}`), nil
	})
	provider, err := NewAnthropicSearchProvider(client, "https://api.vendor.com/v1", "anthropic", "claude", runtime)
	if err != nil {
		t.Fatal(err)
	}
	results, err := provider.SearchFiltered(t.Context(), SearchRequest{Query: "release", Limit: 3,
		AllowedDomains: []string{"example.com"}}, responsesSearchAuthority())
	if err != nil || requests != 2 || len(results) != 1 ||
		results[0].URL != "https://docs.example.com/release" || results[0].Title != "Official" ||
		results[0].Snippet != "released today" {
		t.Fatalf("requests=%d results=%#v err=%v", requests, results, err)
	}
}

func TestDeepSeekMessagesCitationTextIsNotASourceExcerpt(t *testing.T) {
	const response = `{"type":"message","role":"assistant","stop_reason":"end_turn","content":[
		{"type":"server_tool_use","id":"srv1","name":"web_search","input":{"query":"release"}},
		{"type":"web_search_tool_result","tool_use_id":"srv1","content":[
			{"type":"web_search_result","url":"https://docs.example.net/release","title":"Release","snippet":null,"encrypted_content":""},
			{"type":"web_search_result","url":"https://docs.example.net/notes","title":"Notes","snippet":"Source excerpt","encrypted_content":""}]},
		{"type":"text","text":"The generated answer","citations":[
			{"type":"web_search_result_location","url":"https://docs.example.net/release","title":"Release","encrypted_index":"","cited_text":"The generated answer"},
			{"type":"web_search_result_location","url":"https://docs.example.net/notes","title":"Notes","encrypted_index":"","cited_text":"Different answer"},
			{"type":"web_search_result_location","url":"https://unpaired.example.net/","title":"Unpaired","cited_text":"Never a result"}]}]}`
	// On Anthropic cited_text is a quotation; on official DeepSeek it is the
	// model's own answer prefix. Check both the presented and persisted sources.
	for _, tc := range []struct{ host, path, missingSnippet string }{
		{"api.deepseek.com", "/anthropic", ""},
		{"api.vendor.com", "", "The generated answer"},
	} {
		t.Run(tc.host, func(t *testing.T) {
			rt := newResponsesSearchRuntimeStub("fixture-credential")
			rt.mapped = "deepseek-flash"
			requests := 0
			client := responsesSearchTestClientForHost(t, tc.host, func(*http.Request) (*http.Response, error) {
				requests++
				return webResponse(http.StatusOK, http.Header{"Content-Type": {"application/json"}}, response), nil
			})
			p, err := NewAnthropicSearchProvider(client, "https://"+tc.host+tc.path, "fixture", "local", rt)
			if err != nil {
				t.Fatal(err)
			}
			authority := NetworkAuthority{Mode: "allowlist", AllowedTargets: []string{tc.host}}
			store := newMemoryWebStore()
			resolver := &fakeSearchResolver{selection: SearchSelection{Policy: SearchPolicyProviderNative, Backend: p.Name(), SelectionReason: "declared_provider_native", Provider: p, ProviderAuthority: authority, ProviderAuthorityIndependent: true}}
			service := NewService(store, nil, nil).WithSearchProviderResolver(resolver)
			scope := bindSearchProvider(t, service, ExecutionScope{RunID: "run-citations", MissionID: "mission-citations", ModelRoute: "code", Authority: authority})
			got, err := service.Search(t.Context(), scope, SearchRequest{Query: "release", Limit: 3}, "citation-excerpt")
			if err != nil || len(got.Sources) != 2 || len(store.sources) != 2 || requests != 1 {
				t.Fatalf("result=%+v requests=%d err=%v", got, requests, err)
			}
			want := map[string]string{"https://docs.example.net/release": tc.missingSnippet, "https://docs.example.net/notes": "Source excerpt"}
			for _, source := range got.Sources {
				expected, ok := want[source.CanonicalURL]
				persisted, saved := store.sources[scopedMemoryKey(scope.RunID, source.SourceID)]
				if !ok || !saved || source.Snippet != expected || persisted.Snippet != expected {
					t.Errorf("source=%s stored=%q presented=%q want=%q", source.CanonicalURL, persisted.Snippet, source.Snippet, expected)
				}
			}
			checked, err := p.CheckSearchConnection(t.Context(), "release", 3, authority)
			if err != nil || len(checked) != 2 || requests != 2 {
				t.Fatalf("explicit check=%+v requests=%d err=%v", checked, requests, err)
			}
			for _, item := range checked {
				if expected, ok := want[item.URL]; !ok || item.Snippet != expected {
					t.Errorf("check %s snippet=%q want=%q", item.URL, item.Snippet, expected)
				}
			}
		})
	}
}

func TestDeepSeekMessagesMappedModelNamesAreScopedToMessages(t *testing.T) {
	for _, tc := range []struct {
		model   string
		allowed bool
	}{
		{"claude-opus-4-5", true}, {"claude-sonnet-4-5", true}, {"claude-haiku-4-5", true},
		{"gpt-5", false}, {"future-deepseek-model", false}, {"not-claude-opus", false},
		{"claude-opus-", false}, {"claudette", false}, {"claude-sonnet-4/5", false},
	} {
		t.Run(tc.model, func(t *testing.T) {
			rt := newResponsesSearchRuntimeStub("fixture-credential")
			rt.mapped = tc.model
			calls := 0
			client := responsesSearchTestClientForHost(t, "api.deepseek.com", func(r *http.Request) (*http.Response, error) {
				calls++
				var body struct{ Model string }
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Model != tc.model || r.URL.Path != "/anthropic/v1/messages" {
					t.Fatalf("model=%q path=%q err=%v", body.Model, r.URL.Path, err)
				}
				return webResponse(http.StatusOK, http.Header{"Content-Type": {"application/json"}}, `{"type":"message","role":"assistant","stop_reason":"end_turn","content":[{"type":"server_tool_use","id":"s","name":"web_search","input":{"query":"release"}},{"type":"web_search_tool_result","tool_use_id":"s","content":[]}]}`), nil
			})
			authority := NetworkAuthority{Mode: "allowlist", AllowedTargets: []string{"api.deepseek.com"}}
			p, err := NewAnthropicSearchProvider(client, "https://api.deepseek.com/anthropic", "custom", "local", rt)
			if err != nil {
				t.Fatal(err)
			}
			_, err = p.Search(t.Context(), "release", 1, authority)
			if tc.allowed && (err != nil || calls != 1) || !tc.allowed && (err == nil || calls != 0) {
				t.Fatalf("Messages allowed=%v calls=%d err=%v", tc.allowed, calls, err)
			}
			responses, err := NewOpenAIResponsesSearchProvider(client, "https://api.deepseek.com/responses", "custom", "local", rt)
			if err != nil {
				t.Fatal(err)
			}
			before := calls
			if _, err := responses.DeclaredCapabilityBinding(t.Context(), authority); err == nil || calls != before {
				t.Errorf("unlisted Responses ID admitted: calls=%d err=%v", calls, err)
			}
		})
	}
}
