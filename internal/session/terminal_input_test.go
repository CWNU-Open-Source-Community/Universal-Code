package session

import (
	"context"
	"testing"
)

func TestTerminalInputBoundToOneSessionTextAndAttempt(t *testing.T) {
	const id, question, attempt = "session-a", "What is 2+2?", "attempt-1"
	ctx := context.WithValue(t.Context(), terminalInputKey{}, &terminalInput{sessionID: id, text: question})
	for _, bad := range []struct{ session, text string }{{"session-b", question}, {id, "other"}} {
		BindTerminalInputAttempt(ctx, bad.session, bad.text, attempt)
		if IsTerminalInputAttempt(ctx, id, attempt) {
			t.Fatal("mismatched input bound")
		}
	}
	BindTerminalInputAttempt(ctx, id, question, attempt)
	BindTerminalInputAttempt(ctx, id, question, "retry-or-another-segment")
	if !IsTerminalInputAttempt(ctx, id, attempt) || IsTerminalInputAttempt(ctx, "session-b", attempt) ||
		IsTerminalInputAttempt(ctx, id, "retry-or-another-segment") || IsTerminalInputAttempt(t.Context(), id, attempt) {
		t.Fatal("terminal token escaped its single attempt")
	}
}
