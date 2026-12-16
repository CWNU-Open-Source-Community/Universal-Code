package toolgateway

import "errors"

// Only use inputFeedback for fixed diagnostics and trusted numeric limits or
// positions. Decoder errors may contain arbitrary field names or argument data.
type inputFeedback string

func (e inputFeedback) Error() string { return string(e) }

// ToolInputFeedback returns a model-safe hint from a failed input check.
// Wrapping an ordinary error does not make its text safe to disclose.
func ToolInputFeedback(err error) string {
	var hint inputFeedback
	if errors.As(err, &hint) {
		return string(hint)
	}
	return ""
}
