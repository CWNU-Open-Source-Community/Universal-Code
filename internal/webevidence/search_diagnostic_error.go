package webevidence

import (
	"net/http"
	"strconv"
	"strings"
	"time"
)

// SearchDiagnosticError carries only bounded, public failure information.
// Provider bodies, credentials and transport error text are never projected.
type SearchDiagnosticError struct {
	RequestNotAttempted bool
	Code                string
	HTTPStatus          int
	RetryAfter          string
	RateLimitReset      string
	Message             string
}

func (e *SearchDiagnosticError) Error() string { return e.Message }

// A failed bounded POST still returns an empty document. Keep only the
// observed protocol metadata, never a partial body, Location, response object
// or raw header map. Other callers can still inspect the original I/O cause.
type postResponseError struct {
	cause       error
	observation httpHeaderObservation
}

func (e *postResponseError) Error() string { return e.cause.Error() }
func (e *postResponseError) Unwrap() error { return e.cause }

func postResponseFailure(r *http.Response, cause error) error {
	return &postResponseError{cause: cause, observation: observeHTTPHeaders(r.StatusCode, r.Header)}
}

type httpHeaderObservation struct {
	status                     int
	exhausted                  bool
	retryAfter, rateLimitReset string
}

func observeHTTPHeaders(status int, h http.Header) httpHeaderObservation {
	if status < 100 || status > 599 {
		return httpHeaderObservation{}
	}
	o := httpHeaderObservation{status: status}
	if status == http.StatusForbidden || status == http.StatusTooManyRequests {
		o.exhausted = h.Get("X-RateLimit-Remaining") == "0"
		o.retryAfter = diagnosticRetryValue(h.Get("Retry-After"), false)
		o.rateLimitReset = diagnosticRetryValue(h.Get("X-RateLimit-Reset"), true)
	}
	return o
}

// A header's name is allowlisted, not its contents. Keep numbers and HTTP
// dates; providers also use RFC3339 timestamps or durations for reset hints.
func diagnosticRetryValue(raw string, reset bool) string {
	if len(raw) == 0 || len(raw) > 128 || strings.ContainsAny(raw, "\r\n") {
		return ""
	}
	s := strings.TrimSpace(raw)
	if _, err := strconv.ParseUint(s, 10, 64); err == nil {
		return s
	}
	if _, err := http.ParseTime(s); err == nil {
		return s
	}
	if reset {
		if _, err := time.Parse(time.RFC3339, s); err == nil {
			return s
		}
		if d, err := time.ParseDuration(s); err == nil && d >= 0 {
			return s
		}
	}
	return ""
}

func searchHTTPDiagnostic(document HTTPDocument, message string) error {
	return observeHTTPHeaders(document.StatusCode, document.Header).searchDiagnostic(message)
}

func (o httpHeaderObservation) searchDiagnostic(message string) *SearchDiagnosticError {
	code := "provider_rejected"
	switch o.status {
	case http.StatusUnauthorized:
		code = "authentication"
	case http.StatusTooManyRequests:
		code = "rate_limited"
	case http.StatusForbidden:
		if o.exhausted || o.retryAfter != "" {
			code = "rate_limited"
		}
	}
	result := &SearchDiagnosticError{Code: code, HTTPStatus: o.status, Message: message}
	if code == "rate_limited" {
		result.RetryAfter = o.retryAfter
		result.RateLimitReset = o.rateLimitReset
	}
	return result
}
