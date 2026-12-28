package domain

const (
	ThreadFailureToolRequestRejected    = "tool_request_rejected"
	ThreadFailureEmptyModelResponse     = "empty_model_response"
	ThreadFailureInvalidModelResponse   = "invalid_model_response"
	ThreadFailurePaymentRequired        = "payment_required"
	ThreadFailureReplayLimit            = "replay_limit"
	ThreadFailureContextWindowExceeded  = "context_window_exceeded"
	ThreadFailureProviderRateLimit      = "provider_rate_limit"
	ThreadFailureOutputLimit            = "output_limit"
	ThreadFailureFullPermissionNotReady = "full_permission_not_ready"
)

// ThreadBudgetLimit is set only by a local tool-segment budget check for an
// interactive Code input. Neither an HTTP error code nor model text is evidence.
type ThreadBudgetLimit string

const (
	ThreadTurnBudget  ThreadBudgetLimit = "run_turn_limit"
	ThreadTokenBudget ThreadBudgetLimit = "run_token_limit"
	ThreadToolBudget  ThreadBudgetLimit = "run_tool_call_limit"
	ThreadTimeBudget  ThreadBudgetLimit = "run_time_limit"
)

func (limit ThreadBudgetLimit) Error() string { return string(limit) }

func (limit ThreadBudgetLimit) Matches(code string) bool {
	switch limit {
	case ThreadTurnBudget, ThreadTokenBudget, ThreadToolBudget:
		return code == "RESOURCE_EXHAUSTED"
	case ThreadTimeBudget:
		return code == "DEADLINE_EXCEEDED"
	default:
		return false
	}
}

// ThreadTurnFailure is the immutable product-turn outcome. Committing its
// operator message records consumption into the conversation, not success.
type ThreadTurnFailure struct {
	ThreadID           string `json:"thread_id"`
	RunID              string `json:"run_id"`
	HandoffOperationID string `json:"handoff_operation_id"`
	MessageID          string `json:"message_id"`
	AttemptID          string `json:"attempt_id"`
	Turn               int    `json:"turn"`
	UserMessageID      int64  `json:"user_message_id"`
	OutcomeMessageID   int64  `json:"outcome_message_id"`
	ErrorCode          string `json:"error_code"`
	FailureStage       string `json:"failure_stage,omitempty"`
	RetryAfterMillis   int64  `json:"retry_after_millis,omitempty"`
	EventSequence      int64  `json:"-"`
}
