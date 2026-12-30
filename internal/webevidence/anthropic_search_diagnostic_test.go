package webevidence

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestAnthropicDiagnosticReportsBoundedHTTPObservation(t *testing.T) {
	for _, tc := range []struct {
		name               string
		status             int
		code, after, reset string
		failedTransport    bool
	}{
		{"authentication", 401, "authentication", "", "", false},
		{"rate limited", 429, "rate_limited", "75", "1800000000", false},
		{"quota 403", 403, "rate_limited", "15", "", false},
		{"billing rejection", 402, "provider_rejected", "", "", false},
		{"malformed success", 200, "invalid_response", "", "", false},
		{"error envelope", 200, "provider_rejected", "", "", false},
		{"stalled transport", 0, "timeout", "", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sends := 0
			client := responsesSearchTestClient(t, func(*http.Request) (*http.Response, error) {
				sends++
				if tc.failedTransport {
					return nil, context.DeadlineExceeded
				}
				h := http.Header{"Content-Type": {"application/json"}}
				if tc.after != "" {
					h.Set("Retry-After", tc.after)
				}
				if tc.reset != "" {
					h.Set("X-RateLimit-Reset", tc.reset)
				}
				body := `{"error":{"message":"private-fixture-provider-payload"}}`
				if tc.name == "malformed success" {
					body = "broken-json"
				}
				return webResponse(tc.status, h, body), nil
			})
			p, err := NewAnthropicSearchProvider(client, "https://api.vendor.com/v1", "check", "model", newResponsesSearchRuntimeStub("offline-fixture"))
			if err != nil {
				t.Fatal(err)
			}
			_, err = p.CheckSearchConnection(t.Context(), "test query", 1, responsesSearchAuthority())
			var observed *SearchDiagnosticError
			if !errors.As(err, &observed) || observed.RequestNotAttempted || observed.Code != tc.code || observed.HTTPStatus != tc.status || observed.RetryAfter != tc.after || observed.RateLimitReset != tc.reset || sends != 1 {
				t.Fatalf("requests=%d observed=%#v; want one, %s HTTP %d after=%q reset=%q", sends, observed, tc.code, tc.status, tc.after, tc.reset)
			}
			if strings.Contains(err.Error(), "private-fixture") {
				t.Fatal("provider payload escaped")
			}
		})
	}
}

func TestAnthropicDiagnosticLocalFailuresAreNotRequests(t *testing.T) {
	for _, tc := range []struct{ mode, code string }{
		{"authority", "not_authorized"}, {"credential", "authentication"}, {"configuration", "not_configured"}, {"canceled", "network"}, {"deadline", "timeout"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			runtime := newResponsesSearchRuntimeStub("offline-fixture")
			authority := responsesSearchAuthority()
			ctx := t.Context()
			switch tc.mode {
			case "authority":
				authority.AllowedTargets = []string{"other.example.org"}
			case "credential":
				runtime.rotate("")
			case "configuration":
				runtime.apply = func(string, http.Header, map[string]any) error {
					return errors.New("private-fixture-customization-error")
				}
			case "canceled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			case "deadline":
				var cancel context.CancelFunc
				ctx, cancel = context.WithDeadline(ctx, time.Now().Add(-time.Second))
				defer cancel()
			}
			sends := 0
			client := responsesSearchTestClient(t, func(*http.Request) (*http.Response, error) {
				sends++
				return nil, errors.New("unexpected fixture transport call")
			})
			p, err := NewAnthropicSearchProvider(client, "https://api.vendor.com/v1", "check", "model", runtime)
			if err != nil {
				t.Fatal(err)
			}
			_, err = p.CheckSearchConnection(ctx, "test query", 1, authority)
			var diagnostic *SearchDiagnosticError
			if !errors.As(err, &diagnostic) || !diagnostic.RequestNotAttempted || diagnostic.Code != tc.code || diagnostic.HTTPStatus != 0 || sends != 0 {
				t.Fatalf("calls=%d observation=%#v; want unsent %s", sends, diagnostic, tc.code)
			}
		})
	}
}
