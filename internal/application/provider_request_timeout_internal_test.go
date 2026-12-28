package application

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

func TestProviderTotalTimeoutHonorsEarlierCallerAndRunBudget(t *testing.T) {
	for _, test := range []struct {
		name       string
		client     time.Duration
		caller     time.Duration
		budget     int64
		consumed   int64
		wantLocal  bool
		wantBudget bool
	}{
		{name: "configured_request", client: time.Second, caller: 3 * time.Second, budget: 5},
		{name: "caller_deadline", client: 120 * time.Second, caller: 100 * time.Millisecond, budget: 5, wantLocal: true},
		{name: "remaining_run_budget", client: 120 * time.Second, caller: 3 * time.Second, budget: 1, consumed: 900, wantLocal: true, wantBudget: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			cancelled := make(chan struct{})
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.Copy(io.Discard, r.Body)
				<-r.Context().Done()
				close(cancelled)
			}))
			defer server.Close()
			provider, err := llm.NewOpenAICompatibleProvider(llm.OpenAICompatibleConfig{
				Name: "fixture", BaseURL: server.URL, APIKey: "fixture-only", DefaultModel: "model",
				HTTPClient: &http.Client{Timeout: test.client},
			})
			if err != nil {
				t.Fatal(err)
			}
			caller, cancelCaller := context.WithTimeout(t.Context(), test.caller)
			defer cancelCaller()
			// This is the production Supervisor helper, using the persisted Run
			// budget/checkpoint rather than substituting an arbitrary test deadline.
			ctx, cancel := supervisorModelContextWithCause(caller, domain.Budget{TimeoutSeconds: test.budget},
				domain.SupervisorCheckpoint{ExecutionMillis: test.consumed}, 0, errOrdinaryTaskBudgetDeadline)
			defer cancel()
			started := time.Now()
			response, err := provider.Chat(ctx, llm.ChatRequest{Messages: []llm.Message{{Role: "user", Content: "fixture"}}})
			failure := llm.NormalizeProviderError(provider.Name(), err)
			if response != nil || failure == nil || time.Since(started) > 2*time.Second {
				t.Fatalf("earlier deadline did not terminate HTTP: response=%+v failure=%+v", response, failure)
			}
			if test.wantLocal {
				if ctx.Err() != context.DeadlineExceeded || failure.Kind != llm.OutcomeCancelled || !errors.Is(failure, context.DeadlineExceeded) {
					t.Fatalf("caller/Run deadline was confused with client timeout: ctx=%v failure=%+v", ctx.Err(), failure)
				}
			} else if ctx.Err() != nil || failure.Kind != llm.OutcomeRetryable || failure.Reason != llm.ProviderFailureNetwork ||
				errors.Is(failure, context.DeadlineExceeded) {
				t.Fatalf("client timeout was confused with a caller deadline: ctx=%v failure=%+v", ctx.Err(), failure)
			}
			appErr := modelBudgetDeadlineFailure(providerApplicationError(failure), context.Cause(ctx) == errOrdinaryTaskBudgetDeadline)
			var limit domain.ThreadBudgetLimit
			if errors.As(appErr, &limit) != test.wantBudget || (test.wantBudget && limit != domain.ThreadTimeBudget) {
				t.Fatalf("provider/caller vs Run deadline attribution: budget=%v cause=%v error=%v", test.wantBudget, context.Cause(ctx), appErr)
			}
			select {
			case <-cancelled:
			case <-time.After(time.Second):
				t.Fatal("HTTP server did not observe request cancellation")
			}
		})
	}
}

func TestModelBudgetDeadlineCauseExcludesCancelledAndUntypedProvider(t *testing.T) {
	for _, name := range []string{"local", "parent", "cancel", "provider", "disabled", "untagged"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			parent, stopParent := context.WithCancel(t.Context())
			defer stopParent()
			if name == "parent" {
				var expire context.CancelFunc
				parent, expire = context.WithDeadline(parent, time.Now().Add(-time.Second))
				defer expire()
			}
			if name == "cancel" {
				stopParent()
			}
			budget := domain.Budget{TimeoutSeconds: 1}
			cp := domain.SupervisorCheckpoint{ExecutionMillis: 999}
			if name == "provider" {
				cp.ExecutionMillis = 0
			}
			if name == "disabled" {
				budget.TimeoutSeconds = 0
			}
			cause := error(errOrdinaryTaskBudgetDeadline)
			if name == "untagged" {
				cause = context.DeadlineExceeded
			}
			model, cancel := supervisorModelContextWithCause(parent, budget, cp, 0, cause)
			defer cancel()
			var err error
			if name == "provider" || name == "disabled" {
				// A provider can time out without the Run timer expiring.
				err = apperror.Normalize(context.DeadlineExceeded)
			} else {
				select {
				case <-model.Done():
				case <-time.After(2 * time.Second):
					t.Fatal("timer did not settle")
				}
				err = apperror.Normalize(model.Err())
			}
			marked := modelBudgetDeadlineFailure(err, context.Cause(model) == errOrdinaryTaskBudgetDeadline)
			var limit domain.ThreadBudgetLimit
			if errors.As(marked, &limit) != (name == "local") || (name == "local" && limit != domain.ThreadTimeBudget) ||
				apperror.CodeOf(marked) != apperror.CodeOf(err) || marked.Error() != err.Error() || !errors.Is(marked, err) {
				t.Fatalf("case=%s cause=%v limit=%q original=%v actual=%v", name, context.Cause(model), limit, err, marked)
			}
		})
	}
}
