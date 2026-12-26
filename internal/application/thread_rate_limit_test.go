package application_test

import (
	"context"
	"errors"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"strings"
	"testing"
	"time"
)

func TestRateLimitEndsThreadWithSpecificRetryAdvice(t *testing.T) {
	st, run, _, req := toolBoundaryFixture(t, domain.Budget{MaxTurns: 4})
	req.RequestedBy = "http_thread_operator"
	p := &boundaryJourneyProvider{respond: func(context.Context, llm.ChatRequest, int) (*llm.ChatResponse, error) {
		return nil, &llm.ProviderError{Kind: llm.OutcomeRateLimited, Reason: llm.ProviderFailureRateLimit, StatusCode: 429, RetryAfter: time.Hour, Message: "private upstream body"}
	}}
	service := toolBoundaryService(st, st, p)
	result, err := service.Execute(t.Context(), req)
	var failed *application.ThreadTurnFailedError
	if !errors.As(err, &failed) || failed.Failure == nil || !strings.Contains(err.Error(), "1h0m0s") || !strings.Contains(err.Error(), "No automatic retry") || strings.Contains(err.Error(), "private upstream body") {
		t.Fatalf("unsafe or unhelpful failure %v, result %#v", err, result)
	}
	sealed, found, err := st.GetThreadTurnFailure(t.Context(), run.ID, result.Submission.Message.ID)
	if err != nil || !found || sealed.FailureStage != domain.ThreadFailureProviderRateLimit || sealed.RetryAfterMillis != time.Hour.Milliseconds() {
		t.Fatalf("persisted=%#v found=%v err=%v", sealed, found, err)
	}
	_, _ = service.Execute(t.Context(), req)
	if got := len(p.requests); got != 1 {
		t.Fatalf("replayed sealed operation issued %d upstream calls", got)
	}
}
func TestBaseRetryPolicyKeptForUnspecifiedSurface(t *testing.T) {
	p := application.DefaultModelRetryPolicy()
	if p.MaxDelay != 2*time.Second || p.MaxAttempts != 3 {
		t.Fatalf("unexpected policy %#v", p)
	}
}
