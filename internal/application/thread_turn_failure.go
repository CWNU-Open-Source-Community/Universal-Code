package application

import (
	"context"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

// ThreadTurnFailedError confirms a sealed failed product turn, not a generic
// execution error or an uncertain transport result. New intent uses a new key.
type ThreadTurnFailedError struct {
	Cause   error
	Failure *domain.ThreadTurnFailure
}

func (e *ThreadTurnFailedError) Error() string { return e.Cause.Error() }
func (e *ThreadTurnFailedError) Unwrap() error { return e.Cause }

type threadTurnFailureStore interface {
	EndFailedThreadTurn(context.Context, string, string, string) (domain.ThreadTurnFailure, bool, error)
	GetThreadTurnFailure(context.Context, string, string) (domain.ThreadTurnFailure, bool, error)
}

func failedProductTurnError(failure domain.ThreadTurnFailure) error {
	code := apperror.Code(failure.ErrorCode)
	if code == "" {
		code = apperror.CodeFailedPrecondition
	}
	message := "This turn ended with a recorded failure. Your input and completed work are preserved; send a new message to continue this conversation"
	if code == apperror.CodeCancelled {
		message = "This turn was stopped. Your input and completed work are preserved; send a new message to continue this conversation"
	} else if limit := domain.ThreadBudgetLimit(failure.FailureStage); limit.Matches(string(code)) {
		switch limit {
		case domain.ThreadTurnBudget:
			message = "This task reached its turn limit."
		case domain.ThreadTokenBudget:
			message = "This task reached its token limit."
		case domain.ThreadToolBudget:
			message = "This task reached its tool-call limit."
		case domain.ThreadTimeBudget:
			message = "This task reached its execution time limit."
		}
		message += " Completed work is preserved."
	} else if code == apperror.CodeResourceExhausted && failure.FailureStage == domain.ThreadFailureProviderRateLimit {
		message = "The model provider rate-limited this request. No automatic retry is scheduled; send a message to continue later."
		if failure.RetryAfterMillis > 0 && failure.RetryAfterMillis <= int64((time.Duration(1<<63-1))/time.Millisecond) {
			message = "The model provider rate-limited this request and asked for a " + (time.Duration(failure.RetryAfterMillis) * time.Millisecond).String() + " wait. No automatic retry is scheduled; send a message to continue after that wait."
		}
	} else if code == apperror.CodeResourceExhausted && failure.FailureStage == domain.ThreadFailureOutputLimit {
		message = "The model reached its output limit. Ask it to continue in smaller steps."
	} else if code == apperror.CodeResourceExhausted && failure.FailureStage == domain.ThreadFailureContextWindowExceeded {
		message = "The task context exceeds this model's input window. History and completed work are preserved; shorten the current input, shorten or remove a fixed requirement, or select a model with a larger context window"
	} else if code == apperror.CodeFailedPrecondition {
		switch failure.FailureStage {
		case domain.ThreadFailureFullPermissionNotReady:
			message = "Full 权限在当前应用中尚未就绪。请在聊天权限中重新确认 Full，或切换为 Ask / Auto 后重试。"
		case domain.ThreadFailureToolRequestRejected:
			message = "The model's tool request was rejected before this batch executed. Earlier completed actions are preserved; send a new message to continue"
		case domain.ThreadFailureEmptyModelResponse:
			message = "The model returned no usable answer. This turn ended; earlier completed actions are preserved and you can send a new message to continue"
		case domain.ThreadFailurePaymentRequired:
			message = "The model provider requires payment (HTTP 402). Check the account balance or switch models. Completed work is saved."
		case domain.ThreadFailureReplayLimit:
			message = "The model response exceeded the local replay limit. Lower the reasoning effort or continue in smaller steps."
		case domain.ThreadFailureInvalidModelResponse:
			message = "The model returned an invalid response. This turn ended; earlier completed actions are preserved and you can send a new message to continue"
		}
	}
	return &ThreadTurnFailedError{Cause: apperror.New(code, message), Failure: &failure}
}

func (s *ThreadTurnService) closeFailedProductTurn(ctx context.Context, threadID string, handoff domain.RunExecutionHandoff) (domain.ThreadTurnFailure, bool, error) {
	store, ok := s.threads.store.(threadTurnFailureStore)
	if !ok {
		return domain.ThreadTurnFailure{}, false, nil
	}
	return closeFailedProductTurn(ctx, store, threadID, handoff)
}

func closeFailedProductTurn(ctx context.Context, store threadTurnFailureStore, threadID string,
	handoff domain.RunExecutionHandoff,
) (domain.ThreadTurnFailure, bool, error) {
	if handoff.Result == nil || handoff.Result.Status != domain.RunExecutionHandoffFailed {
		return domain.ThreadTurnFailure{}, false, nil
	}
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	return store.EndFailedThreadTurn(settleCtx, threadID, handoff.Operation.RunID, handoff.Operation.ID)
}
