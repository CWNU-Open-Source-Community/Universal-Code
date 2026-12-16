package domain

const MaxSupervisorToolFeedbackReasonChars = 1024

// SupervisorToolFeedback summarizes native batches rejected before execution
// in one Supervisor attempt. ToolRound counts completed execution rounds at
// the latest rejection. A later result makes Reason stale, not the totals.
type SupervisorToolFeedback struct {
	ModelAttempt   int
	ToolRound      int
	RejectedRounds int
	RejectedCalls  int
	Consecutive    int
	Reason         string
}
