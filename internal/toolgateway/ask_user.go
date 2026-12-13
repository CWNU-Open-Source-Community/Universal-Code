package toolgateway

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/redact"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/tools"
)

const AskUserTool ToolName = "ask_user"

var askUserDefinition = ToolDefinition{
	Name: AskUserTool, Class: ClassRunMemory, Approval: ApprovalAutomatic,
	Description: "Ask the user a question in this chat and wait for their answer. Give each question a short distinct id. Options are suggestions; the user can always write another answer. Send independent questions as ask_user calls in the same batch. The reply lists the questions and answers in their original order.",
	InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["id","question"],"properties":{"id":{"type":"string","pattern":"^[A-Za-z0-9_-]{1,64}$"},"question":{"type":"string","minLength":1,"maxLength":512},"options":{"type":"array","maxItems":8,"uniqueItems":true,"items":{"type":"string","minLength":1,"maxLength":128}}}}`),
}

func normalizeAskUserPayload(_ ToolName, payload json.RawMessage) (json.RawMessage, error) {
	q, err := decodeStructuredPayload[domain.ThreadQuestion](payload)
	if err != nil {
		return nil, err
	}
	if err := q.Validate(); err != nil {
		return nil, err
	}
	canonical, err := json.Marshal(q)
	if err == nil && string(canonical) != redact.String(string(canonical)) {
		return nil, errors.New("remove protected secrets from the question")
	}
	return canonical, err
}

func (g *Gateway) invokeAskUser(ctx context.Context, call ToolCall) (Outcome, error) {
	payload, err := normalizeAskUserPayload(call.Name, call.Payload)
	if err != nil {
		return Outcome{}, err
	}
	if len(call.Arguments) != 0 || call.RequestedBy != "run_supervisor" || call.RunID == "" || call.SessionID == "" || call.AgentID == "" || call.AgentAttemptID == "" || call.LeaseID == "" || call.LeaseGeneration <= 0 {
		return Outcome{}, errors.New("ask_user requires the current root Supervisor turn")
	}
	checked := g.checker.CheckToolCall(tools.Call{Name: string(AskUserTool), Args: map[string]string{"payload": string(payload)}})
	if !checked.Allowed || checked.NeedsApproval {
		checked.Allowed = false
		return deniedOutcome(call, checked)
	}
	decision, err := gatewayDecision(checked, ApprovalAutomatic, "low")
	if err != nil {
		return Outcome{}, err
	}
	// The accepted call itself is the durable question. No second dispatch or
	// external side effect is needed when a pending call is replayed.
	now := time.Now().UTC()
	return validateOutcome(Outcome{Call: safeToolCall(call), Decision: decision,
		Execution: &Execution{Backend: "thread_question", Status: StatusCompleted, StartedAt: now, CompletedAt: &now},
		Result:    &Result{Status: StatusCompleted, MIME: "application/json", CompletedAt: now, Metadata: map[string]string{"next_action": "wait_for_user"}}}, nil)
}
