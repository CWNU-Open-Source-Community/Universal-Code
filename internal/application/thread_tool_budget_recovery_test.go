package application_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

func TestThreadToolBudgetRecoveryAfterReopen(t *testing.T) {
	for _, action := range []domain.RootActionKind{domain.RootActionFinish, domain.RootActionContinue} {
		t.Run(string(action), func(t *testing.T) {
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), "tool-budget.db")
			st := openRunCreationStore(t, path)
			workspace := saveRunCreationWorkspace(t, st)
			readme := filepath.Join(workspace.RootPath, "README.md")
			if err := os.WriteFile(readme, []byte("original text\n"), 0600); err != nil {
				t.Fatal(err)
			}
			_, run, err := application.NewRunService(st).Create(ctx, application.CreateRunRequest{
				Goal: "Edit and verify the README", Profile: "code", Surface: "code", Phase: "deliver",
				WorkspaceID: workspace.ID, ModelRoute: "tool-loop/model", Interactive: true,
				Budget: domain.Budget{MaxTurns: 8, MaxToolCalls: 3},
			})
			if err != nil {
				t.Fatal(err)
			}
			input := application.ExecuteThreadTurnRequest{
				Version: domain.ThreadMessageProtocolVersion, ThreadID: domain.InitialThreadID(run.ID),
				Content: "Change README.md to reviewed text", OperationKey: "tool-budget-apply-review", RequestedBy: "tui_operator",
			}
			provider := &boundaryJourneyProvider{}
			provider.respond = func(_ context.Context, request llm.ChatRequest, index int) (*llm.ChatResponse, error) {
				switch index {
				case 1:
					return boundaryRead("read", 1), nil
				case 2:
					return boundaryPropose("propose"), nil
				case 3:
					return boundaryApply("apply", approveBoundaryEdit(t, st, run)), nil
				case 4:
					assertBoundaryPrompt(t, request)
					if action == domain.RootActionContinue {
						return textResponse(rootActionResponse(action, "Verify the applied edit next", "", "")), nil
					}
					return textResponse(rootActionResponse(action, "Applied the edit", "done", "")), nil
				default:
					return nil, fmt.Errorf("unexpected model call %d", index)
				}
			}
			first, err := toolBoundaryService(st, st, provider).Execute(ctx, input)
			checkOutcome := func(err error) {
				t.Helper()
				if action == domain.RootActionContinue {
					var failed *application.ThreadTurnFailedError
					if !errors.As(err, &failed) || apperror.CodeOf(err) != apperror.CodeResourceExhausted {
						t.Fatalf("expected sealed tool exhaustion, got %v", err)
					}
				} else if err != nil {
					t.Fatal(err)
				}
			}
			checkOutcome(err)
			usage, err := st.GetToolCallUsage(ctx, run.ID)
			if err != nil || usage.Consumed != 3 || usage.Remaining != 0 {
				t.Fatalf("initial tool usage=%+v err=%v", usage, err)
			}
			if err := st.Close(); err != nil {
				t.Fatal(err)
			}

			reopened := openRunCreationStore(t, path)
			resumed := &scriptedToolProvider{responses: []*llm.ChatResponse{
				boundaryRead("verify", 1),
				textResponse(rootActionResponse(domain.RootActionFinish, "Verified the edit", "done", "")),
			}}
			turns := toolBoundaryService(reopened, reopened, resumed)
			next := input
			next.OperationKey, next.Content = "tool-budget-verify-review", "Read README.md and verify the applied edit"
			result, err := turns.Execute(ctx, next)
			s := result.Submission
			if err != nil || !s.SuccessorCreated || s.PredecessorRunID != run.ID || s.Run.ID == run.ID ||
				s.Thread.ID != input.ThreadID || s.Thread.ActiveRunID != s.Run.ID || s.Message.Status != domain.OperatorSteeringCommitted {
				t.Fatalf("explicit input: successor=%t predecessor=%s run=%s thread=%s status=%s err=%v",
					s.SuccessorCreated, s.PredecessorRunID, s.Run.ID, s.Thread.ID, s.Message.Status, err)
			}
			requests := resumed.Requests()
			if len(requests) != 2 || !hasToolSpec(requests[0], "workspace_read") || !hasToolResult(requests[1], "reviewed text") {
				t.Fatalf("successor did not read the approved edit in one tool call: requests=%d", len(requests))
			}
			replay, err := turns.Execute(ctx, input)
			checkOutcome(err)
			if !replay.Replayed || replay.Submission.Message.ID != first.Submission.Message.ID {
				t.Fatal("original operation lost its persisted outcome")
			}
			retry, err := turns.Execute(ctx, next)
			if err != nil || !retry.Replayed || retry.Submission.Message.ID != s.Message.ID || len(resumed.Requests()) != 2 {
				t.Fatalf("retry duplicated work: requests=%d err=%v", len(resumed.Requests()), err)
			}
			old, err := reopened.GetToolCallUsage(ctx, run.ID)
			if err != nil || old.Consumed != 3 || old.Remaining != 0 || old.LastCharge != usage.LastCharge {
				t.Fatalf("predecessor tool ledger changed: %+v err=%v", old, err)
			}
			fresh, err := reopened.GetToolCallUsage(ctx, s.Run.ID)
			if err != nil || fresh.Consumed != 1 || fresh.Remaining != 2 {
				t.Fatalf("successor tool usage=%+v err=%v", fresh, err)
			}
			assertOneBoundaryTranscriptInput(t, reopened, input.ThreadID, input.Content)
			assertOneBoundaryTranscriptInput(t, reopened, input.ThreadID, next.Content)
		})
	}
}

func TestThreadToolBudgetRecoveryRequiresFreshExplicitInput(t *testing.T) {
	ctx := t.Context()
	st, run, _, input := toolBoundaryFixture(t, domain.Budget{MaxTurns: 8, MaxToolCalls: 1})
	provider := &scriptedToolProvider{responses: []*llm.ChatResponse{
		boundaryRead("read", 1),
		textResponse(rootActionResponse(domain.RootActionFinish, "Read README.md", "done", "")),
		textResponse(rootActionResponse(domain.RootActionFinish, "Acknowledged", "done", "")),
	}}
	turns := toolBoundaryService(st, st, provider)
	if _, err := turns.Execute(ctx, input); err != nil {
		t.Fatal(err)
	}
	next := input
	next.OperationKey, next.Content = "automatic-followup", "Continue the review"
	if _, err := turns.ExecuteAutomatic(ctx, next); apperror.CodeOf(err) != apperror.CodeResourceExhausted || len(provider.Requests()) != 2 {
		t.Fatalf("automatic continuation ignored exhaustion: calls=%d err=%v", len(provider.Requests()), err)
	}
	next.OperationKey, next.ObservedRunID = "observed-followup", run.ID
	result, err := turns.Execute(ctx, next)
	if err != nil || result.Submission.Run.ID != run.ID || result.Submission.SuccessorCreated || len(provider.Requests()) != 3 {
		t.Fatalf("observed follow-up changed run: run=%s calls=%d err=%v", result.Submission.Run.ID, len(provider.Requests()), err)
	}
	usage, err := st.GetToolCallUsage(ctx, run.ID)
	if err != nil || usage.Consumed != 1 || usage.Remaining != 0 {
		t.Fatalf("non-explicit input refilled tool budget: %+v err=%v", usage, err)
	}
}
