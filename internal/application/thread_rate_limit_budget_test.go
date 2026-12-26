package application_test

import (
	"context"
	"errors"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"testing"
	"time"
)

func TestRateLimitWaitsShareBudgetWithoutCallerDeadline(t *testing.T) {
	st, _, _, req := toolBoundaryFixture(t, domain.Budget{MaxTurns: 4, TimeoutSeconds: 2})
	req.RequestedBy = "http_thread_operator"
	p := &boundaryJourneyProvider{respond: func(context.Context, llm.ChatRequest, int) (*llm.ChatResponse, error) {
		return nil, &llm.ProviderError{Kind: llm.OutcomeRateLimited, Reason: llm.ProviderFailureRateLimit, StatusCode: 429, RetryAfter: 1250 * time.Millisecond}
	}}
	var failed *application.ThreadTurnFailedError
	_, err := toolBoundaryService(st, st, p).Execute(context.Background(), req)
	if !errors.As(err, &failed) || failed.Failure == nil || failed.Failure.FailureStage != domain.ThreadFailureProviderRateLimit || len(p.requests) != 2 {
		t.Fatalf("expected two calls and rate-limit stop, got %d calls, err=%v", len(p.requests), err)
	}
}
