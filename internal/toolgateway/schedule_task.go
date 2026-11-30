package toolgateway

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"cyberagent-workbench/internal/domain"
	"cyberagent-workbench/internal/redact"
)

const ScheduleTaskTool ToolName = "schedule_task"

type ScheduleTaskExecutor interface {
	ExecuteScheduleTask(context.Context, ToolCall) (json.RawMessage, error)
}

type ScheduleTaskInput struct {
	Action   string     `json:"action"`
	ID       string     `json:"id,omitempty"`
	Revision int64      `json:"expected_revision,omitempty"`
	Prompt   string     `json:"prompt,omitempty"`
	At       *time.Time `json:"at,omitempty"`
	Timezone string     `json:"timezone,omitempty"`
	Interval *int64     `json:"interval_seconds,omitempty"`
	MaxRuns  *int       `json:"max_runs,omitempty"`
	Offset   int        `json:"offset,omitempty"`
}

var scheduleTaskDefinition = ToolDefinition{Name: ScheduleTaskTool, Class: ClassRunMemory, Approval: ApprovalAutomatic,
	Description: "Manage scheduled tasks that run a prompt in this chat. list/get read tasks; create requires a prompt and an RFC3339 start time; update changes the specified fields. Use interval_seconds for a periodic schedule (0 = once); max_runs defaults to 1 for once and 30 for periodic. Create and update save a paused task for the user to confirm in Automations. Updating a task replaces its ID and cancels the old schedule. Cancel deletes future triggers and retains history. Pause/resume/cancel/update require its current revision. A confirmed task runs with the usual chat permissions.",
	InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["action"],"properties":{"action":{"enum":["list","get","create","update","pause","resume","cancel"]},"id":{"type":"string","maxLength":256},"expected_revision":{"type":"integer","minimum":1},"prompt":{"type":"string","maxLength":2048},"at":{"type":"string","format":"date-time"},"timezone":{"type":"string","description":"IANA timezone, defaults to UTC"},"interval_seconds":{"type":"integer","minimum":0,"maximum":2592000},"max_runs":{"type":"integer","minimum":1,"maximum":10000},"offset":{"type":"integer","minimum":0}}}`)}

func NormalizeScheduleTask(_ ToolName, raw json.RawMessage) (json.RawMessage, error) {
	p, err := decodeStructuredPayload[ScheduleTaskInput](raw)
	if err != nil {
		return nil, err
	}
	p.Prompt = strings.TrimSpace(p.Prompt)
	if len([]rune(p.Prompt)) > 2048 || strings.ContainsRune(p.Prompt, 0) || redact.String(p.Prompt) != p.Prompt {
		return nil, errors.New("provide a task prompt of at most 2048 characters without credentials")
	}
	if p.At != nil {
		at := p.At.UTC()
		p.At = &at
	}
	if p.Timezone != "" {
		if _, err := time.LoadLocation(p.Timezone); err != nil {
			return nil, errors.New("use an IANA timezone")
		}
	}
	if (p.Interval != nil && (*p.Interval < 0 || *p.Interval > domain.MaxScheduledJobIntervalSeconds)) ||
		(p.MaxRuns != nil && (*p.MaxRuns < 1 || *p.MaxRuns > domain.MaxScheduledJobRounds)) {
		return nil, errors.New("schedule interval or run count is out of range")
	}
	edits := p.Prompt != "" || p.At != nil || p.Timezone != "" || p.Interval != nil || p.MaxRuns != nil
	switch p.Action {
	case "list":
		if p.ID != "" || edits || p.Revision != 0 || p.Offset < 0 {
			return nil, errors.New("list accepts only an optional offset")
		}
	case "create":
		if p.ID != "" || p.At == nil || p.Prompt == "" || p.Revision != 0 || p.Offset != 0 {
			return nil, errors.New("create requires a start time and prompt")
		}
	case "get", "update", "pause", "resume", "cancel":
		if !domain.ValidAgentID(p.ID) || strings.ContainsRune(p.ID, 0) || p.Offset != 0 || (edits != (p.Action == "update")) ||
			(p.Action == "get" && p.Revision != 0) || (p.Action != "get" && p.Revision < 1) {
			return nil, errors.New("provide the task ID, its current revision for changes, and at least one field for update")
		}
	default:
		return nil, errors.New("unknown schedule action")
	}
	return json.Marshal(p)
}

func (g *Gateway) invokeScheduleTask(ctx context.Context, call ToolCall) (Outcome, error) {
	return g.invokeMemoryJSON(ctx, call, g.scheduleTasks.ExecuteScheduleTask)
}
