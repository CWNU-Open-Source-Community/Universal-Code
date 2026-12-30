package webevidence

import "errors"

// Normal searches expose only the stable qualification reason. The explicit
// one-request connectivity check can additionally project the sanitized HTTP
// observation or a local/unsent diagnostic from the exact same exchange.
type anthropicSearchExchangeError struct {
	reason     error
	diagnostic error
}

func (e *anthropicSearchExchangeError) Error() string { return e.reason.Error() }
func (e *anthropicSearchExchangeError) Unwrap() error { return e.reason }

func anthropicExchangeDiagnostic(err error) error {
	var failure *anthropicSearchExchangeError
	if errors.As(err, &failure) {
		return failure.diagnostic
	}
	return nativeSearchDiagnostic("invalid_response", 0)
}

func anthropicSearchResponseDiagnostic(err error, status int) *SearchDiagnosticError {
	reason := nativeSearchQualificationReason(err)
	if reason == NativeSearchReasonResponseInvalid {
		reason = "invalid_response"
	}
	return nativeSearchDiagnostic(reason, status)
}
