package application

import (
	"context"
	"sort"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

const outputRecoveryGuidance = "The last response reached its output limit while preparing a file change. None of that batch was dispatched. Continue from the recorded results without repeating completed operations. Do not reconstruct or append truncated JSON. For a new file, create a small, valid, useful skeleton first. For an existing file, make one small exact-hash patch. Wait for its result, then add the other sections in separate rounds and verify the result. Follow all original requirements and approval rules."

const rejectedInputGuidance = "Your last tool batch was rejected before dispatch. No tool from it ran. The arguments must be a complete JSON object with unique keys and correctly escaped strings. Rebuild a smaller call from the recorded results. For large file edits, split the work into small changes and check each result. Do not repeat completed operations. Follow the current tool schemas and permission rules."

// The failed model attempt is already settled. Transport numbers are durable
// across retries and process restarts for this tool round and steering input.
func (call modelCallResult) canReplanOutput(turn domain.SupervisorTurn, request llm.ChatRequest, repair int) bool {
	a := call.Attempt
	if !call.FailureRecorded || len(request.Tools) == 0 || repair != 0 || a.TransportNumber() < 1 || a.TransportNumber() >= a.MaxAttempts ||
		a.SupervisorAttemptID != turn.Checkpoint.AttemptID ||
		supervisorModelBudgetExhausted(turn.Run.Budget, turn.Checkpoint, 0) {
		return false
	}
	if cap := turn.Run.Budget.MaxTokens; cap > 0 && cap-turn.Checkpoint.TotalTokens <= int64(estimateModelRequestTokens(request)) {
		return false
	}
	return true
}

func (call modelCallResult) canReplanFile(turn domain.SupervisorTurn, request llm.ChatRequest, repair int) bool {
	if !call.FileCallTruncated || call.Attempt.TransportNumber() != 1 || call.Attempt.FailureReason != llm.ProviderFailureOutputLimit ||
		!call.canReplanOutput(turn, request, repair) {
		return false
	}
	for _, tool := range request.Tools {
		if tool.Name == "workspace_change" {
			return true
		}
	}
	return false
}

// Do not reserve the entire advertised completion capacity on top of an
// already large request. Overflow that cannot leave any room for output still
// goes through the normal compaction/receipt path; never silently drop input.
func fitSupervisorOutput(request llm.ChatRequest, window llm.ContextWindow, budget domain.Budget, checkpoint domain.SupervisorCheckpoint) llm.ChatRequest {
	if !window.UsesOutputCapacity() || request.MaxTokens <= 0 {
		return request
	}
	input := estimateModelRequestTokens(request)
	available := window.WindowTokens - window.SafetyMarginTokens - input
	if available > 0 {
		request.MaxTokens = min(request.MaxTokens, available)
	}
	if budget.MaxTokens > 0 {
		left := budget.MaxTokens - checkpoint.TotalTokens - int64(input)
		if left > 0 && left < int64(request.MaxTokens) {
			request.MaxTokens = int(left)
		}
	}
	return request
}

// Recheck the final, assembled prompt on every transport attempt. A recovery
// includes new guidance and can cost more input than the failed request, even
// on unknown models and endpoints with an explicit operator policy.
func fitDispatchOutput(request llm.ChatRequest, window llm.ContextWindow, budget domain.Budget, checkpoint domain.SupervisorCheckpoint, replanning bool) (llm.ChatRequest, error) {
	if !window.UsesOutputCapacity() && !replanning {
		return request, nil
	}
	if budget.MaxTokens > 0 {
		remaining := budget.MaxTokens - checkpoint.TotalTokens - int64(estimateModelRequestTokens(request))
		if remaining <= 0 {
			return llm.ChatRequest{}, apperror.New(apperror.CodeResourceExhausted, "remaining task budget cannot cover the model input")
		}
		if remaining < int64(request.MaxTokens) {
			request.MaxTokens = int(remaining)
		}
	}
	return request, nil
}

// Size a model-selected ceiling to the unreserved balance. The downstream
// reservation remains authoritative if a concurrent call or price change
// consumes the balance before dispatch.
func (s *MonetaryBudgetService) fitOutputCost(ctx context.Context, run domain.Run, ref llm.ModelRef, request llm.ChatRequest) (llm.ChatRequest, error) {
	if s == nil || s.store == nil || run.Budget.MaxCostUSD <= 0 || request.MaxTokens <= 0 {
		return request, nil
	}
	window, ok := request.PreparedContextWindow()
	if !ok || !window.UsesOutputCapacity() {
		return request, nil
	}
	snapshot, found, err := s.store.ActivePriceSnapshot(ctx)
	if err != nil {
		return request, apperror.Normalize(err)
	}
	if !found || !snapshot.Active(s.now()) {
		return request, nil // ReserveModelCall reports the missing price.
	}
	entry, ok := snapshot.Lookup(ref.Provider, ref.Model)
	if !ok {
		return request, nil
	}
	usage, err := s.Usage(ctx, run.ID)
	if err != nil {
		return request, err
	}
	bytes, tools := estimateModelRequestBytes(request), int64(len(request.Tools))
	// Search for the first unaffordable output length, using the same
	// rounding, cache price and tool costs as the reservation.
	affordable := sort.Search(request.MaxTokens, func(i int) bool {
		return entry.ReserveCost(bytes, int64(i+1), tools) > usage.RemainingMicros
	})
	if affordable > 0 {
		request.MaxTokens = affordable
	}
	return request, nil
}
