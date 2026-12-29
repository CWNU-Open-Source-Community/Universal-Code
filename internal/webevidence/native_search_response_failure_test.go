package webevidence

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

type interruptedSearchBody struct {
	io.Reader
	closeErr error
	closed   bool
	reads    int
}

func (b *interruptedSearchBody) Read(p []byte) (int, error) { b.reads++; return b.Reader.Read(p) }
func (b *interruptedSearchBody) Close() error               { b.closed = true; return b.closeErr }

type searchReadFailure struct{}

func (searchReadFailure) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestNativeSearchDiagnosticsKeepReceivedStatusOnPOSTFailure(t *testing.T) {
	for _, adapter := range []string{"responses", "messages"} {
		for _, tc := range []struct {
			name                               string
			status                             int
			code, after, reset                 string
			readFails, closeFails, invalidHint bool
		}{
			{name: "forbidden redirect", status: 307, code: "provider_rejected"},
			{name: "rate limited before cut body", status: 429, code: "rate_limited", after: "73", reset: "1800000000", readFails: true},
			{name: "quota signaled before close failure", status: 403, code: "rate_limited", reset: "1800000000", closeFails: true},
			{name: "broken successful body is not success", status: 200, code: "network", readFails: true},
			{name: "untrusted retry hints", status: 429, code: "rate_limited", readFails: true, invalidHint: true},
			{name: "no response", code: "timeout"},
		} {
			t.Run(adapter+"/"+tc.name, func(t *testing.T) {
				requests := 0
				var body *interruptedSearchBody
				client := responsesSearchTestClient(t, func(*http.Request) (*http.Response, error) {
					requests++
					if tc.status == 0 {
						return nil, context.DeadlineExceeded
					}
					headers := make(http.Header)
					headers.Set("Location", "https://other.example/private-marker")
					headers.Set("X-Private", "private-marker")
					headers.Set("Content-Type", "application/json")
					if tc.status == 403 {
						headers.Set("X-RateLimit-Remaining", "0")
					}
					headers.Set("Retry-After", tc.after)
					headers.Set("X-RateLimit-Reset", tc.reset)
					if tc.invalidHint {
						headers.Set("Retry-After", "private-marker")
						headers.Set("X-RateLimit-Reset", "private-marker")
					}
					body = &interruptedSearchBody{Reader: strings.NewReader("private-marker")}
					if tc.readFails {
						body.Reader = io.MultiReader(body.Reader, searchReadFailure{})
					}
					if tc.closeFails {
						body.closeErr = errors.New("private-marker")
					}
					return &http.Response{StatusCode: tc.status, Header: headers, Body: body}, nil
				})
				var p NativeSearchProvider
				var err error
				runtime := newResponsesSearchRuntimeStub("offline-fixture")
				if adapter == "responses" {
					p, err = NewOpenAIResponsesSearchProvider(client, "https://api.vendor.com/v1/responses", "check", "model", runtime)
				} else {
					p, err = NewAnthropicSearchProvider(client, "https://api.vendor.com/v1", "check", "model", runtime)
				}
				if err != nil {
					t.Fatal(err)
				}
				_, err = p.CheckSearchConnection(t.Context(), "test query", 1, responsesSearchAuthority())
				var d *SearchDiagnosticError
				if !errors.As(err, &d) || d.RequestNotAttempted || d.HTTPStatus != tc.status || d.Code != tc.code || d.RetryAfter != tc.after || d.RateLimitReset != tc.reset || strings.Contains(d.Message, "private-marker") {
					t.Errorf("observed=%#v; want %s HTTP %d after=%q reset=%q", d, tc.code, tc.status, tc.after, tc.reset)
				}
				if requests != 1 || (body != nil && (!body.closed || (tc.status == 307 && body.reads != 0))) {
					t.Errorf("requests=%d body=%#v", requests, body)
				}
				if s := p.QualificationSnapshot(t.Context(), responsesSearchAuthority()); s.Status != SearchQualificationUnqualified {
					t.Errorf("failed diagnostic changed qualification: %+v", s)
				}
			})
		}
	}
}

// The same allowlist applies whether the body completes or is interrupted.
func TestSearchDiagnosticRetryHintGrammar(t *testing.T) {
	for _, tc := range []struct {
		raw                  string
		wantRetry, wantReset bool
	}{
		{"0", true, true},
		{"Sun, 06 Nov 1994 08:49:37 GMT", true, true},
		{"2026-12-08T12:30:00Z", false, true},
		{"6m0s", false, true},
		{"-10s", false, false},
		{"private-marker", false, false},
		{"7\r\nX-Private: marker", false, false},
		{strings.Repeat("1", 129), false, false},
	} {
		var h = make(http.Header)
		h.Set("Retry-After", tc.raw)
		h.Set("X-RateLimit-Reset", tc.raw)
		o := observeHTTPHeaders(http.StatusTooManyRequests, h).searchDiagnostic("fixed message")
		if (o.RetryAfter != "") != tc.wantRetry || (o.RateLimitReset != "") != tc.wantReset {
			t.Errorf("raw=%q, retry=%q reset=%q", tc.raw, o.RetryAfter, o.RateLimitReset)
		}
	}
}
