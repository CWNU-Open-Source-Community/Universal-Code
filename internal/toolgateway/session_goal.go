package toolgateway

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"cyberagent-workbench/internal/domain"
	"cyberagent-workbench/internal/redact"
)

const SessionGoalTool ToolName = "session_goal"

type SessionGoalInput struct {
	Action          string  `json:"action"`
	Objective       string  `json:"objective,omitempty"`
	Status          string  `json:"status,omitempty"`
	Progress        *string `json:"progress,omitempty"`
	ExpectedVersion *int64  `json:"expected_version,omitempty"`
}

type SessionGoalExecutor interface {
	ExecuteSessionGoal(context.Context, ToolCall) (json.RawMessage, error)
}

var sessionGoalDefinition = ToolDefinition{Name: SessionGoalTool, Class: ClassRunMemory, Approval: ApprovalAutomatic,
	Description: "Track a user-requested persistent goal in this chat. get reads the latest objective, progress, status and version. create starts a goal when the user asks (expected_version=0 for the first goal, or the last completed/cancelled version for a new one). update requires the current version and a revised objective, status or progress note. Mark verified work completed, or set blocked/paused/cancelled when appropriate. An active goal can continue the same input within this Run's existing budget and permissions. Waiting for the user or approval takes precedence.",
	InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["action"],"properties":{"action":{"enum":["get","create","update"]},"objective":{"type":"string","minLength":1,"maxLength":2048},"status":{"enum":["active","paused","blocked","completed","cancelled"]},"progress":{"type":"string","maxLength":2048},"expected_version":{"type":"integer","minimum":0}}}`)}

func NormalizeSessionGoalPayload(_ ToolName, raw json.RawMessage) (json.RawMessage, error) {
	input, err := decodeStructuredPayload[SessionGoalInput](raw)
	if err != nil {
		return nil, err
	}
	input.Objective = redact.String(strings.TrimSpace(input.Objective))
	if input.Progress != nil {
		v := redact.String(strings.TrimSpace(*input.Progress))
		input.Progress = &v
	}
	if utf8.RuneCountInString(input.Objective) > 2048 || (input.Progress != nil && utf8.RuneCountInString(*input.Progress) > 2048) {
		return nil, errors.New("goal objective and progress must be at most 2048 characters")
	}
	switch input.Action {
	case "get":
		if input.ExpectedVersion != nil || input.Objective != "" || input.Status != "" || input.Progress != nil {
			return nil, errors.New("goal get accepts only action")
		}
	case "create":
		if input.ExpectedVersion == nil || *input.ExpectedVersion < 0 || input.Objective == "" || input.Status != "" {
			return nil, errors.New("goal create requires objective and expected_version")
		}
	case "update":
		if input.ExpectedVersion == nil || *input.ExpectedVersion < 1 ||
			(input.Progress == nil && input.Status == "" && input.Objective == "") || (input.Status != "" && !domain.ValidSessionGoalStatus(input.Status)) {
			return nil, errors.New("goal update requires a positive expected_version and an objective, status or progress note")
		}
	default:
		return nil, errors.New("invalid session goal action")
	}
	return json.Marshal(input)
}

func (g *Gateway) invokeSessionGoal(ctx context.Context, call ToolCall) (Outcome, error) {
	return g.invokeMemoryJSON(ctx, call, g.sessionGoal.ExecuteSessionGoal)
}
