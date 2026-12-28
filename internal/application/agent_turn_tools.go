package application

import (
	"context"
	"errors"
	"fmt"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

// A turn awaiting a human or child, a strictly lifecycle-only correction,
// and a final scheduling decision cannot accept native tools. These are
// response-mode violations, not errors in an otherwise eligible proposal.
func (boundary supervisorSegmentBoundaryState) checkToolResponse(awaitingInput toolgateway.ToolName,
	awaitingChild string, protocolRepair int, repairReason string,
) error {
	_, continuationRepair := domain.SupervisorThreadContinueRepairRound(repairReason)
	_, textToolRepair := domain.SupervisorTextToolRepairRound(repairReason)
	switch {
	case awaitingInput != "":
		return fmt.Errorf("%s requires user input; return root_lifecycle action=wait", awaitingInput)
	case awaitingChild != "":
		return errors.New("pending child wait must release the Run lease before further tool calls")
	case protocolRepair != 0 && !domain.IsSupervisorToolRequestRepair(repairReason) && !continuationRepair && !textToolRepair:
		return errors.New("protocol repair response cannot request tools")
	case boundary.MaxRoundsReached:
		return fmt.Errorf("supervisor tool round limit of %d was exhausted",
			domain.MaxSupervisorToolRounds)
	case boundary.ToolBudgetZero:
		return errors.New("supervisor tool-call budget is exhausted for this run")
	case boundary.ContextPressure:
		return errors.New("private-history context window pressure prevents further tool calls in this segment")
	}
	return nil
}

type agentToolAdvance struct {
	feedback        domain.SupervisorToolFeedback
	waitingApproval bool
}

// advanceAgentTools handles one model response. It never commits a user
// message or chooses a lifecycle action. Every admitted batch goes through
// the same durable dispatch path, including recovery after an interruption.
func (s *AgentRunner) advanceAgentTools(ctx context.Context, turn *domain.SupervisorTurn, result *LifecycleResult,
	prepared *agentTurnPreparation, call modelCallResult, offered []llm.ToolSpec, searchUnavailable bool,
) (agentToolAdvance, error) {
	response := call.Response
	err := s.preflightAgentTools(ctx, *turn, prepared, offered, response, searchUnavailable)
	var rejection *supervisorToolCallRejection
	if err != nil && !errors.As(err, &rejection) {
		return agentToolAdvance{}, s.failReceivedModelOutput(ctx, result, turn, call.Attempt, *response, err)
	}
	if err := s.recordAgentToolProposal(ctx, turn, result, call, offered, rejection); err != nil {
		return agentToolAdvance{}, err
	}
	if rejection != nil {
		feedback, err := s.store.SupervisorToolFeedback(ctx, turn.Checkpoint)
		if err != nil {
			return agentToolAdvance{}, apperror.Normalize(err)
		}
		if err := verifyAgentToolFeedback(feedback, call.Attempt); err != nil {
			return agentToolAdvance{}, err
		}
		return agentToolAdvance{feedback: feedback}, nil
	}

	prepared.toolRounds, err = s.store.ListSupervisorToolRounds(ctx, turn.Checkpoint)
	if err != nil {
		return agentToolAdvance{}, apperror.Normalize(err)
	}
	if err := s.requirePinnedProjectInstructionToolOrigins(ctx, *turn, prepared.toolRounds); err != nil {
		return agentToolAdvance{}, s.recordFailure(ctx, result, err, 0)
	}
	var waitingApproval bool
	prepared.toolRounds, waitingApproval, err = s.resumeSupervisorTools(ctx, *turn, prepared.toolRounds, prepared.tools.standardCode)
	if err != nil {
		return agentToolAdvance{}, apperror.Normalize(err)
	}
	if waitingApproval {
		return agentToolAdvance{waitingApproval: true}, nil
	}

	result.ToolRounds, result.ToolCalls = supervisorToolStats(prepared.toolRounds)
	return agentToolAdvance{}, nil
}

func (s *AgentRunner) activeSupervisorWorkItems(ctx context.Context, runID string) ([]domain.WorkItem, error) {
	return s.store.ListWorkItems(ctx, domain.WorkItemFilter{
		RunID:    runID,
		Statuses: []domain.WorkItemStatus{domain.WorkItemInProgress, domain.WorkItemBlocked, domain.WorkItemPending},
		Limit:    maxSupervisorWorkItems,
	})
}

// Settle the provider once, whether its proposal passed validation or was
// rejected. Only accepted arguments and associated commentary are eligible
// for tool dispatch or assistant replay.
func (s *AgentRunner) recordAgentToolProposal(ctx context.Context, turn *domain.SupervisorTurn,
	result *LifecycleResult, call modelCallResult, offered []llm.ToolSpec, rejection *supervisorToolCallRejection,
) error {
	response := *call.Response
	if rejection == nil {
		if commentary, ok := prepareModelPublicCommentary(s.checker, turn.Checkpoint, call.Attempt, response.Text); ok {
			eventCtx, cancel := supervisorModelEventContext(ctx)
			_, err := s.store.RecordSupervisorModelPublicCommentary(eventCtx, turn.Checkpoint, call.Attempt, commentary)
			cancel()
			if err != nil {
				return s.failReceivedModelOutput(ctx, result, turn, call.Attempt, response, err)
			}
		}
	}
	call.Attempt.Outcome = llm.OutcomeSuccess
	var updated domain.SupervisorCheckpoint
	var err error
	eventCtx, cancel := supervisorModelEventContext(ctx)
	if rejection != nil {
		response.ToolRequestRejection = llm.NewToolRequestRejection(response.ToolCalls, offered)
		reason := supervisorToolFeedbackReason(response.ToolCalls, offered, response.ToolRequestRejection, rejection)
		updated, err = s.store.RecordSupervisorToolFeedback(eventCtx, turn.Checkpoint, call.Attempt, response, reason)
	} else if attributed, ok := s.store.(supervisorAgentAttributionStore); ok {
		updated, err = attributed.RecordSupervisorModelCompletedForAgent(eventCtx, turn.Checkpoint, call.Attempt, response,
			domain.AgentAttribution{AgentID: turn.Agent.ID, AgentAttemptID: turn.Checkpoint.AttemptID, Source: domain.AgentAttributionRecorded})
	} else {
		updated, err = s.store.RecordSupervisorModelCompleted(eventCtx, turn.Checkpoint, call.Attempt, response)
	}
	cancel()
	if err != nil {
		return s.failReceivedModelOutput(ctx, result, turn, call.Attempt, response, err)
	}
	turn.Checkpoint, result.Checkpoint = updated, updated
	result.ModelOutcome = llm.OutcomeSuccess
	if s.monetary != nil {
		if err := s.settleModelAccounting(ctx, updated.RunID, call.Attempt, response.Usage, len(response.ToolCalls)); err != nil {
			return s.recordFailure(ctx, result, err, 0)
		}
	}
	return nil
}
