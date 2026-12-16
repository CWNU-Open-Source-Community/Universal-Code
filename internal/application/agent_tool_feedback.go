package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

// preflightAgentTools is the only place a rejected proposal can become
// feedback. No member of the batch has crossed the dispatch boundary.
// Authority, replay and storage failures must never be recast as bad inputs.
func (s *AgentRunner) preflightAgentTools(ctx context.Context, turn domain.SupervisorTurn,
	prepared *agentTurnPreparation, offered []llm.ToolSpec, response *llm.ChatResponse,
	searchUnavailable bool,
) error {
	// A freshly selected permission invalidates the old model offer, never a
	// durable tool. No call has been admitted, so a fresh proposal is safe.
	if err := s.requireSupervisorPermissionCurrent(ctx, prepared.tools.permission); err != nil {
		if errors.Is(err, errAgentPermissionChanged) {
			return rejectSupervisorToolCall(-1, err)
		}
		return err
	}
	options := prepared.tools.options
	if searchUnavailable {
		options.WebEvidence.Capabilities.SearchAvailable = false
	}
	options.OfficeDocument = supervisorOffersTool(offered, string(toolgateway.OfficeDocumentTool))
	calls, err := prepareSupervisorToolCalls(response.ToolCalls, turn.Run.ID, turn.Checkpoint.NextTurn,
		len(prepared.toolRounds)+1, turn.Mode.Surface, turn.Mode.Phase, prepared.tools.permission.Mode,
		prepared.tools.skillCandidateEnabled, s.debugTerminalEnabled, options)
	if err != nil {
		return err
	}
	for i, call := range calls {
		if !supervisorOffersTool(offered, call.Name) {
			return rejectSupervisorToolCall(i, errors.New("tool not offered for this request"))
		}
	}
	calls, err = s.bindCommandRuntimeCalls(ctx, calls)
	if err != nil {
		return err
	}
	if response.Replay != nil {
		response.Replay, err = response.Replay.BindToolCalls(calls)
		if err != nil {
			return err
		}
	}
	response.ToolCalls = calls
	return nil
}

// Dispatch must never resume from a stale or foreign observation.
func verifyAgentToolFeedback(feedback domain.SupervisorToolFeedback, attempt llm.ModelAttempt) error {
	if feedback.ModelAttempt != attempt.Number || feedback.ToolRound != attempt.ToolRound {
		return apperror.New(apperror.CodeConflict, "tool feedback no longer matches the model attempt")
	}
	return nil
}

// Only committed native call/result pairs belong in provider replay. A
// rejected batch has neither a safe assistant payload nor a matching call
// ID. Deliver its bounded observation through the existing host-state block.
func agentToolFeedbackFact(f domain.SupervisorToolFeedback, completedRounds int, toolsAvailable bool) string {
	if f.ModelAttempt == 0 || f.ToolRound != completedRounds {
		return ""
	}
	reason, _ := json.Marshal(f.Reason)
	fact := fmt.Sprintf(`{"tool_feedback":{"status":"not_executed","consecutive":%d,"reason":%s}}`, f.Consecutive, reason)
	guidance := "Use only verified results. Do not repeat completed work or claim effects from a rejected call."
	if toolsAvailable {
		guidance += " Correct the inputs or choose another available approach. If no more tools are needed, answer from the evidence or explain what remains blocked."
		if f.Consecutive > 1 {
			guidance += " Multiple proposals made no progress. Change the request instead of repeating it."
		}
	}
	return strings.Join([]string{fact, guidance}, "\n")
}
