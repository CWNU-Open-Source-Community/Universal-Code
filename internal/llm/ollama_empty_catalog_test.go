package llm

import (
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func ollamaCatalogResponse(t *testing.T, body string) *OllamaProvider {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/tags" {
			t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(server.Close)
	return newTestOllamaProvider(t, server)
}

func TestOllamaExplicitEmptyCatalog(t *testing.T) {
	ctx := t.Context()
	mock := NewMockProvider()
	router := NewRouter(ModelRef{Provider: mock.Name(), Model: DefaultMockModel})
	router.RegisterProvider(mock)
	router.RegisterProvider(ollamaCatalogResponse(t, `{"models":[]}`))

	t.Run("provider-filtered list", func(t *testing.T) {
		got, err := router.ListProviderModels(ctx, OllamaDefaultName)
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("empty catalog: got %#v, err %v", got, err)
		}
	})
	t.Run("aggregate keeps other providers", func(t *testing.T) {
		want, err := mock.ListModels(ctx)
		if err != nil || len(want) == 0 {
			t.Fatalf("invalid control catalog: %#v, %v", want, err)
		}
		got, err := router.ListModels(ctx)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("aggregate: got %#v, err %v; want %#v", got, err, want)
		}
	})
}

func TestOllamaEmptyCatalogIsNotAnInvalidOrFailedResponse(t *testing.T) {
	for _, tc := range []struct {
		name   string
		body   string
		reason ProviderFailureReason
	}{
		{"missing field", `{}`, ProviderFailureProtocolIncompatible},
		{"null field", `{"models":null}`, ProviderFailureProtocolIncompatible},
		{"top-level null", `null`, ProviderFailureProtocolIncompatible},
		{"wrong type", `{"models":{}}`, ProviderFailureProtocolIncompatible},
		{"truncated", `{"models":[`, ProviderFailureProtocolIncompatible},
		{"missing model name", `{"models":[{}]}`, ProviderFailureProtocolIncompatible},
		{"too many models", `{"models":[` + strings.Repeat(`{"name":"tiny"},`, maxOllamaModels) + `{"name":"tiny"}]}`, ProviderFailureProtocolIncompatible},
		{"error with empty array", `{"models":[],"error":"not found"}`, ProviderFailureModelNotFound},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := ollamaCatalogResponse(t, tc.body)
			got, err := provider.ListModels(t.Context())
			if got != nil || err == nil || ProviderErrorReason(err) != tc.reason {
				t.Fatalf("invalid catalog: got %#v, err %v; want reason %v", got, err, tc.reason)
			}
		})
	}
}
