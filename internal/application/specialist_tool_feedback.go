package application

import (
	"context"
	"errors"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

const specialistToolBoundaryInstruction = "The child tool-round limit is reached. Return the final specialist_lifecycle.v1 result using observed evidence."

// Deciding a batch and dispatching it are separate operations. An input
// rejection is safe to feed back only before the store admits any calls.
// In particular, a policy, authority, replay, or commit error is never a
// request for the model to try the same operation again.
func (r *SubagentRunner) recordSpecialistProposal(ctx context.Context, store specialistToolStore,
	ref domain.AgentAttemptRef, model llm.ModelAttempt, response llm.ChatResponse,
	input string, offered []llm.ToolSpec, catalogue workerToolCatalogue,
) (domain.AgentAttempt, bool, error) {
	if len(offered) == 0 {
		return domain.AgentAttempt{}, false, errors.New("child final decision cannot request tools")
	}
	if err := response.Usage.Validate(); err != nil {
		return domain.AgentAttempt{}, false, err
	}
	decision := r.checker.CheckText("specialist_assistant_response", response.Text)
	if !decision.Allowed || decision.NeedsApproval {
		return domain.AgentAttempt{}, false, errors.New("child model tool response was denied")
	}
	proposal := response
	calls, err := specialistProposedCalls(response.ToolCalls, offered, catalogue)
	if err == nil {
		proposal.ToolCalls = calls
		var charged domain.AgentAttempt
		charged, err = store.RecordSpecialistToolModelCompleted(ctx, ref, model, proposal, input, decision)
		if err == nil {
			return charged, false, nil
		}
	}
	var rejection *domain.SpecialistToolRejection
	if !errors.As(err, &rejection) {
		return domain.AgentAttempt{}, false, err
	}

	// Bind the private diagnostic to the provider's original calls, never
	// to an adapter's rewritten arguments. Only the bounded reason is sent.
	response.ToolRequestRejection = llm.NewToolRequestRejection(response.ToolCalls, offered)
	reason := specialistToolFeedbackReason(response.ToolCalls, offered, response.ToolRequestRejection, rejection)
	charged, err := store.RecordSpecialistToolFeedback(ctx, ref, model, response, reason)
	return charged, true, err
}

func specialistProposedCalls(calls []llm.ToolCall, offered []llm.ToolSpec, catalogue workerToolCatalogue) ([]llm.ToolCall, error) {
	if len(calls) > domain.MaxSpecialistToolCalls {
		return nil, &domain.SpecialistToolRejection{Index: -1, Err: errors.New("child native tool batch exceeds its bound")}
	}
	for i, call := range calls {
		if !supervisorOffersTool(offered, call.Name) {
			return nil, &domain.SpecialistToolRejection{Index: i, Err: errors.New("tool not offered for this request")}
		}
	}
	if catalogue.tools != nil {
		return catalogue.normalizeCommandCalls(calls)
	}
	return calls, nil
}
