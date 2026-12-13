package toolgateway

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/redact"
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
	Description: "Track a user-requested chat goal. Get its objective, progress, status and version. Create with expected_version=0 or the last completed/cancelled version. Update with the current version. An active goal continues within the Run budget and permissions. Wait for required input or approval. Mark completion after verification.",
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
