package modelregistry

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

func registryForStreamTest(t *testing.T, d ProviderDefinition) (*Registry, routeSettings) {
	t.Helper()
	s := routeSettings{ProviderDefinitionsSettingKey: providerDefinitionSetting(t, d, 1)}
	r, err := newRegistry(func(string) (string, bool) { return "", false }, func(_ context.Context, p string) (string, bool, error) {
		return "credential-fixture-0123456789", p == d.ID, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = r.LoadRouteSettings(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	return r, s
}

func TestStreamingDiagnosticChecksBoundProtocol(t *testing.T) {
	for _, tc := range []struct {
		name, transport string
		status          int
		catalog, hint   bool
	}{
		{"responses", ProviderTransportOpenAIResponses, 200, false, false},
		{"chat", ProviderTransportOpenAIChatCompletions, 200, false, false},
		{"missing terminal", ProviderTransportOpenAIResponses, 200, false, false},
		{"responses recommended", ProviderTransportOpenAIChatCompletions, 500, true, true},
		{"different model", ProviderTransportOpenAIChatCompletions, 404, true, false},
		{"catalog refused", ProviderTransportOpenAIChatCompletions, 500, true, false},
		{"auth", ProviderTransportOpenAIChatCompletions, 401, false, false},
		{"payment", ProviderTransportOpenAIChatCompletions, 402, false, false},
		{"limit", ProviderTransportOpenAIChatCompletions, 429, false, false},
		{"already responses", ProviderTransportOpenAIResponses, 500, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var posts, gets atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer credential-fixture-0123456789" {
					t.Error("credential lost")
				}
				if r.Method == http.MethodGet {
					gets.Add(1)
					if r.URL.Path != "/v1/models" {
						t.Errorf("wrong catalog: %q", r.URL.Path)
					}
					if tc.name == "catalog refused" {
						http.Error(w, "secret upstream prose", 403)
						return
					}
					id := "wire-code"
					if tc.name == "different model" {
						id = "acme-code"
					}
					fmt.Fprintf(w, `{"data":[{"id":%q,"supported_endpoint_types":["openai-response","openai-response-compact"]}]}`, id)
					return
				}
				posts.Add(1)
				path := "/v1/chat/completions"
				if tc.transport == ProviderTransportOpenAIResponses {
					path = "/v1/responses"
				}
				var body struct {
					Stream bool
					Model  string
					Tools  []json.RawMessage
				}
				if r.Method != http.MethodPost || r.URL.Path != path || r.Header.Get("Accept") != "text/event-stream" ||
					json.NewDecoder(r.Body).Decode(&body) != nil || !body.Stream || body.Model != "wire-code" || len(body.Tools) > 0 {
					t.Error("unexpected probe binding")
				}
				if tc.status != 200 {
					http.Error(w, `{"error":{"message":"secret upstream prose"}}`, tc.status)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				writeTimeoutStreamStart(w, tc.transport)
				writeTimeoutStreamDelta(w, tc.transport)
				if tc.name != "missing terminal" {
					writeTimeoutStreamEnd(w, tc.transport, 1)
				}
			}))
			defer server.Close()
			d := validCustomDefinition(server.URL + "/v1")
			d.Transport = tc.transport
			d.AdvancedConfig = json.RawMessage(`{"model_mapping":{"acme-code":"wire-code"}}`)
			r, s := registryForStreamTest(t, d)
			original := s[ProviderDefinitionsSettingKey]
			got, err := r.DiagnoseAndRecord(t.Context(), s, d.ID, d.DefaultModel)
			if err != nil || posts.Load() != 1 || gets.Load() > 1 || (gets.Load() == 1) != tc.catalog ||
				s[ProviderDefinitionsSettingKey] != original || got.ToolCalled || got.ResponseContentReturned || !got.ModelCalled {
				t.Fatalf("unexpected requests or state change: result=%+v calls=%d/%d err=%v", got, posts.Load(), gets.Load(), err)
			}
			if (got.SuggestedTransport != "") != tc.hint || tc.hint && (got.SuggestedTransport != ProviderTransportOpenAIResponses ||
				got.QualificationStatus != QualificationStatusProtocolMismatch || got.Retryable || got.FailureReason != llm.ProviderFailureProtocolIncompatible) {
				t.Fatalf("incorrect transport hint: %+v", got)
			}
			if tc.status != 200 && (got.UpstreamHTTPStatus != tc.status || got.Status != DiagnosticUnreachable) ||
				tc.status == 200 && (got.UpstreamHTTPStatus != 0 || (got.Status == DiagnosticReachable) != (tc.name != "missing terminal")) {
				t.Fatalf("wrong terminal: %+v", got)
			}
			if strings.Contains(fmt.Sprint(got, s), "secret upstream prose") {
				t.Fatal("gateway message escaped")
			}
		})
	}
}

func TestQualificationCarriesOnlyUpstreamFailureStatus(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "private gateway prose", http.StatusServiceUnavailable)
	}))
	defer server.Close()
	d := validCustomDefinition(server.URL + "/v1")
	r, s := registryForStreamTest(t, d)
	result, err := r.QualifyHarness(t.Context(), s, d.ID, d.DefaultModel)
	if err != nil || result.UpstreamHTTPStatus != 503 || result.ModelCalls != 1 || result.Harness.RootEligible || strings.Contains(fmt.Sprint(result, s), "private gateway prose") {
		t.Fatalf("incorrect failed qualification: %+v, %v", result, err)
	}
}

func TestProtocolSuggestionPreservesKnownErrorsAndConflictingCatalog(t *testing.T) {
	const only = `{"id":"acme-code","supported_endpoint_types":["openai-response"]}`
	for _, tc := range []struct {
		code       string
		httpStatus int
		reason     llm.ProviderFailureReason
		retryable  bool
		lookup     bool
	}{
		{"invalid_api_key", 400, llm.ProviderFailureAuthentication, false, false},
		{"rate_limit_exceeded", 400, llm.ProviderFailureRateLimit, true, false},
		{"model_not_found", 404, llm.ProviderFailureModelNotFound, false, false},
		{"overloaded_error", 422, llm.ProviderFailureCapacity, true, false},
		{"request_timeout", 400, llm.ProviderFailureNetwork, true, false},
		{"conflict", 500, llm.ProviderFailureNetwork, true, true},
		{"incomplete", 500, llm.ProviderFailureNetwork, true, true},
	} {
		t.Run(tc.code, func(t *testing.T) {
			var gets atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					gets.Add(1)
					data := only
					switch tc.code {
					case "conflict":
						data += `,{"id":"acme-code","supported_endpoint_types":["openai"]}`
					case "incomplete":
						for i := range 513 {
							data += fmt.Sprintf(`,{"id":"other-%d"}`, i)
						}
					}
					fmt.Fprintf(w, `{"data":[%s]}`, data)
					return
				}
				w.WriteHeader(tc.httpStatus)
				fmt.Fprintf(w, `{"error":{"code":%q,"message":"not diagnostic output"}}`, tc.code)
			}))
			defer srv.Close()
			d := validCustomDefinition(srv.URL + "/v1")
			r, _ := registryForStreamTest(t, d)
			got, err := r.Diagnose(t.Context(), d.ID, d.DefaultModel)
			if err != nil || got.FailureReason != tc.reason || got.Retryable != tc.retryable || got.SuggestedTransport != "" || got.UpstreamHTTPStatus != tc.httpStatus || (gets.Load() == 1) != tc.lookup || gets.Load() > 1 {
				t.Fatalf("code=%s reason=%s retry=%t hint=%q GET=%d err=%v", tc.code, got.FailureReason, got.Retryable, got.SuggestedTransport, gets.Load(), err)
			}
		})
	}
}
