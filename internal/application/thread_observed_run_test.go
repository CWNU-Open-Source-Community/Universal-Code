package application_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

// Change the real Run after preparation, immediately before the real SQLite
// message transaction. Checking only once in the input handler fails this test.
type beforeObservedCommit struct {
	*store.SQLiteStore
	once   sync.Once
	change func()
}

func (st *beforeObservedCommit) CommitThreadMessage(ctx context.Context, req domain.ThreadMessageIntentRequest, runID string, files []session.PreparedEvidenceAttachment) (domain.OperatorSteeringEnqueueResult, error) {
	if req.ObservedRunID != "" {
		st.once.Do(st.change)
	}
	return st.SQLiteStore.CommitThreadMessage(ctx, req, runID, files)
}

func TestObservedRunAtCommitHonorsNaturalCompletionOnly(t *testing.T) {
	for _, state := range []domain.RunStatus{domain.RunCompleted, domain.RunWaitingApproval, domain.RunCancelled, domain.RunPaused, domain.RunFailed} {
		t.Run(string(state), func(t *testing.T) {
			provider := &lifecycleProvider{responses: []string{rootActionResponse(domain.RootActionFinish, "accepted", "complete", "")}}
			db, _, request := threadControlFixture(t, provider)
			th, err := db.GetThread(t.Context(), request.ThreadID)
			if err != nil {
				t.Fatal(err)
			}
			runs := application.NewRunService(db)
			run, err := runs.Start(t.Context(), th.ActiveRunID)
			if err != nil {
				t.Fatal(err)
			}
			request.ObservedRunID = run.ID
			st := &beforeObservedCommit{SQLiteStore: db, change: func() {
				var e error
				switch state {
				case domain.RunWaitingApproval:
					mission, err := db.GetMission(t.Context(), run.MissionID)
					if err != nil {
						t.Fatal(err)
					}
					_, e = transitionRunForThreadTest(t.Context(), db, mission, run, state)
				case domain.RunCompleted:
					_, e = runs.Complete(t.Context(), run.ID)
				case domain.RunPaused:
					_, e = runs.Pause(t.Context(), run.ID)
				case domain.RunCancelled:
					_, e = runs.Cancel(t.Context(), run.ID)
				case domain.RunFailed:
					_, e = runs.Fail(t.Context(), run.ID, "fixture")
				}
				if e != nil {
					t.Fatal(e)
				}
			}}
			router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
			router.RegisterProvider(provider)
			turns := application.NewThreadTurnService(st, application.NewRunLifecycleControlService(st), application.NewRunExecutionHandoffService(st, router, policy.NewDefaultChecker()))
			result, err := turns.Execute(t.Context(), request)
			if state == domain.RunWaitingApproval {
				if err != nil || result.Submission.Run.ID != run.ID || result.Submission.Run.Status != state ||
					result.Submission.Message.Status != domain.OperatorSteeringPending || result.Execution != nil ||
					result.ExecutionStarted || result.ModelCalled || result.ToolCalled || provider.calls != 0 {
					t.Fatalf("changed approval wait: status=%s message=%s calls=%d err=%v",
						result.Submission.Run.Status, result.Submission.Message.Status, provider.calls, err)
				}
				return
			}
			if state == domain.RunCompleted {
				if err != nil || result.Submission.Message.ID == "" || result.Submission.Run.ID == run.ID || result.Submission.Thread.ID != th.ID || provider.calls != 1 {
					t.Fatalf("natural successor=%+v err=%v calls=%d", result, err, provider.calls)
				}
				return
			}
			var rejected *application.ThreadMessageNotQueuedError
			if !errors.As(err, &rejected) || result.Submission.Message.ID != "" || provider.calls != 0 {
				t.Fatalf("stale input was accepted/unknown: %+v err=%v calls=%d", result, err, provider.calls)
			}
			rows, err := db.ListRuns(t.Context(), domain.RunFilter{})
			if err != nil || len(rows) != 1 || rows[0].Status != state {
				t.Fatalf("input changed stopped Run (%s): %+v %v", state, rows, err)
			}
			intent, found, err := db.InspectThreadMessageIntent(t.Context(), domain.ThreadMessageIntentRequest{ThreadID: th.ID, ObservedRunID: run.ID, Content: request.Content, OperationKey: request.OperationKey, RequestedBy: request.RequestedBy})
			if err != nil || !found || !intent.Rejected || intent.MessageID != "" {
				t.Fatalf("rejection not durable: %+v %v", intent, err)
			}
			// After seeing the stop the user can make a new, explicit submission.
			request.ObservedRunID = ""
			request.OperationKey = "new-explicit-after-observed-stop"
			result, err = turns.Execute(t.Context(), request)
			if err != nil || result.Submission.Message.ID == "" || provider.calls != 1 {
				t.Fatalf("new explicit intent blocked: %+v %v calls=%d", result, err, provider.calls)
			}
			if state == domain.RunCancelled || state == domain.RunFailed {
				// An explicit fresh Enter may already have created a successor:
				// it is not a valid destination for a different stale key.
				request.ObservedRunID, request.OperationKey = run.ID, "another-input-seen-before-stop"
				stale, err := turns.Execute(t.Context(), request)
				if !errors.As(err, &rejected) || stale.Submission.Message.ID != "" || provider.calls != 1 {
					t.Fatalf("old Run leaked into fresh successor: %+v err=%v", stale, err)
				}
			}
		})
	}
}
