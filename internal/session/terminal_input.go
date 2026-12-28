package session

import (
	"context"
	"strings"
	"sync/atomic"
)

type terminalInputKey struct{}

// The terminal's Enter handler creates one token for one local submission. It
// is not a wire option, an operator label, or a claim made by a model.
type terminalInput struct {
	sessionID, text string
	attempt         atomic.Pointer[string]
}

func (m *Manager) SendTerminalInput(ctx context.Context, sessionID, input string) (SendResult, error) {
	typed := strings.TrimSpace(input)
	if typed == "" || strings.HasPrefix(typed, "/") {
		return m.Send(ctx, sessionID, input)
	}
	token := &terminalInput{sessionID: sessionID, text: typed}
	return m.Send(context.WithValue(ctx, terminalInputKey{}, token), sessionID, input)
}

// BindTerminalInputAttempt is called after a fresh, idle Code turn starts.
// A retry, restored checkpoint, or subsequent tool segment cannot rebind it.
func BindTerminalInputAttempt(ctx context.Context, sessionID, text, attemptID string) {
	token, _ := ctx.Value(terminalInputKey{}).(*terminalInput)
	if token != nil && token.sessionID == sessionID && token.text == text && attemptID != "" {
		token.attempt.CompareAndSwap(nil, &attemptID)
	}
}

func IsTerminalInputAttempt(ctx context.Context, sessionID, attemptID string) bool {
	token, _ := ctx.Value(terminalInputKey{}).(*terminalInput)
	if token == nil || token.sessionID != sessionID {
		return false
	}
	bound := token.attempt.Load()
	return bound != nil && *bound == attemptID
}
