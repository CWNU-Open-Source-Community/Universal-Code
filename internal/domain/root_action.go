package domain

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

const RootLifecycleVersion = "root_lifecycle.v1"

const maxRootActionFieldRunes = 16 * 1024

type RootActionKind string

const (
	RootActionContinue RootActionKind = "continue"
	RootActionFinish   RootActionKind = "finish"
	RootActionWait     RootActionKind = "wait"
)

// RootWaitCause describes an application-owned wait boundary. It is not
// part of the provider lifecycle JSON.
type RootWaitCause string

const RootWaitTurnLimit RootWaitCause = "turn_limit"

type RootAction struct {
	Version   string         `json:"version"`
	Kind      RootActionKind `json:"action"`
	Message   string         `json:"message"`
	Summary   string         `json:"summary,omitempty"`
	Reason    string         `json:"reason,omitempty"`
	WaitCause RootWaitCause  `json:"-"`
}

func (a RootAction) Validate() error {
	if strings.TrimSpace(a.Version) != RootLifecycleVersion {
		return fmt.Errorf("root action version must be %q", RootLifecycleVersion)
	}
	if strings.TrimSpace(a.Message) == "" {
		return errors.New("root action message is required")
	}
	if !utf8.ValidString(string(a.Kind)) {
		return errors.New("root action kind must be valid UTF-8")
	}
	if utf8.RuneCountInString(string(a.Kind)) > 32 {
		return errors.New("root action kind exceeds 32 characters")
	}
	for name, value := range map[string]string{
		"message": a.Message,
		"summary": a.Summary,
		"reason":  a.Reason,
	} {
		if !utf8.ValidString(value) {
			return fmt.Errorf("root action %s must be valid UTF-8", name)
		}
		if utf8.RuneCountInString(value) > maxRootActionFieldRunes {
			return fmt.Errorf("root action %s exceeds %d characters", name, maxRootActionFieldRunes)
		}
	}
	switch a.Kind {
	case RootActionContinue:
		if strings.TrimSpace(a.Summary) != "" || strings.TrimSpace(a.Reason) != "" {
			return errors.New("continue action cannot include summary or reason")
		}
	case RootActionFinish:
		if strings.TrimSpace(a.Summary) == "" {
			return errors.New("finish action summary is required")
		}
		if strings.TrimSpace(a.Reason) != "" {
			return errors.New("finish action cannot include reason")
		}
	case RootActionWait:
		if strings.TrimSpace(a.Reason) == "" {
			return errors.New("wait action reason is required")
		}
		if strings.TrimSpace(a.Summary) != "" {
			return errors.New("wait action cannot include summary")
		}
	default:
		return fmt.Errorf("unsupported root action %q", a.Kind)
	}
	return nil
}

// PlainReplyAction accepts a bounded legacy public answer, never a protocol fragment.
func PlainReplyAction(raw string) (RootAction, bool) {
	if len(raw) > 64*1024 || !utf8.ValidString(raw) {
		return RootAction{}, false
	}
	message := strings.TrimSpace(raw)
	if message == "" {
		return RootAction{}, false
	}
	lower := strings.ToLower(message)
	if strings.HasPrefix(message, "{") || strings.HasPrefix(message, "[") ||
		strings.HasPrefix(message, `"`) || strings.HasPrefix(message, "```") ||
		strings.Contains(lower, RootLifecycleVersion) {
		return RootAction{}, false
	}
	action := RootAction{
		Version: RootLifecycleVersion,
		Kind:    RootActionContinue,
		Message: message,
	}
	if err := action.Validate(); err != nil {
		return RootAction{}, false
	}
	return action, true
}
