package app

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
)

func TestTUIThreadOrdinarySubmitReusesOwnerAndStableIntent(t *testing.T) {
	a, provider, db := newExecContinueTestApp(t)
	runs := application.NewRunService(db)
	_, run, err := runs.Create(t.Context(), application.CreateRunRequest{
		Goal: "Build and test", Profile: "review", WorkspaceID: "exec-ws", ModelRoute: provider.Name() + "/model", Interactive: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	turns := a.newTUIThreadTurns()
	threadID, found, err := turns.ResolveThreadForSession(t.Context(), run.SessionID)
	if err != nil || !found || threadID != domain.InitialThreadID(run.ID) {
		t.Fatalf("binding=%q found=%v err=%v", threadID, found, err)
	}

	// Hold the actual foreground owner just after the SQLite receipt, not a
	// simulated busy flag. The second Enter races into this same owner.
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	admitted := make(chan application.SubmitThreadMessageResult, 1)
	resume := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := turns.SubmitThreadTurn(ctx, threadID, run.SessionID, "Build the project", "tui-owner-first-operation", "", func(s application.SubmitThreadMessageResult) {
			admitted <- s
			select {
			case <-resume:
			case <-ctx.Done():
			}
		})
		done <- err
	}()
	select {
	case s := <-admitted:
		if _, err := db.GetOperatorSteering(ctx, s.Message.ID); err != nil {
			t.Fatalf("callback before durable submission: %v", err)
		}
	case err := <-done:
		t.Fatalf("ended before admission: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	const follow = "Skip installation and just run tests"
	queued, err := turns.SubmitThreadTurn(ctx, threadID, run.SessionID, follow, "tui-owner-second-operation", run.ID, nil)
	if err != nil || queued.Submission.Message.Status != domain.OperatorSteeringPending || queued.ExecutionStarted {
		t.Fatalf("not queued: %+v, %v", queued, err)
	}
	close(resume)
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	replay, err := turns.SubmitThreadTurn(ctx, threadID, run.SessionID, follow, "tui-owner-second-operation", run.ID, nil)
	if err != nil || replay.Submission.Message.ID != queued.Submission.Message.ID || replay.Submission.Message.Status != domain.OperatorSteeringCommitted {
		t.Fatalf("replay=%+v err=%v", replay, err)
	}
	// Even when a caller loses its response context, the operation can be
	// recognized read-only; the same key with different text is NOT proof.
	lost, abort := context.WithCancel(ctx)
	abort()
	recovered, err := turns.SubmitThreadTurn(lost, threadID, run.SessionID, follow, "tui-owner-second-operation", run.ID, nil)
	s := recovered.Submission
	if err == nil || s.Message.ID != queued.Submission.Message.ID || s.Session.ID != s.Message.SessionID ||
		s.Run.ID != s.Message.RunID || s.Run.SessionID != s.Session.ID || s.Thread.MissionID != s.Run.MissionID ||
		s.Thread.ID != threadID || s.Run.MissionID == "" || s.Session.Status == "" {
		t.Fatalf("failed to recover bound admission from the read-only record: %+v err=%v", recovered, err)
	}
	mismatch, err := turns.SubmitThreadTurn(lost, threadID, run.SessionID, "different draft", "tui-owner-second-operation", run.ID, nil)
	if err == nil || mismatch.Submission.Message.ID != "" {
		t.Fatalf("key alone must not confirm different text: %+v err=%v", mismatch, err)
	}
	provider.mu.Lock()
	calls := len(provider.requests)
	provider.mu.Unlock()
	if calls != 2 {
		t.Fatalf("expected two model calls, got %d", calls)
	}
	current, err := db.GetRun(ctx, run.ID)
	if err != nil || current.Status != domain.RunRunning {
		t.Fatalf("normal model finish must retain active Run: %v, %v", current.Status, err)
	}
	// When the Run itself has concluded (not just the last model response),
	// Enter binds a new Run/Session to the same Thread and same intent.
	if _, err := runs.Complete(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	next, err := turns.SubmitThreadTurn(ctx, threadID, run.SessionID, "Show test results", "tui-owner-next-operation", run.ID, nil)
	if err != nil || next.Submission.Thread.ID != threadID || next.Submission.Run.ID == run.ID || next.Submission.Session.ID == run.SessionID {
		t.Fatalf("wrong continuation: %+v err=%v", next, err)
	}
}

func TestTUIThreadResolveFallbackOnlyForUnboundSession(t *testing.T) {
	a, p, db := newExecContinueTestApp(t)
	turns := a.newTUIThreadTurns()
	legacy, err := a.newSessionManager().Create(t.Context(), "exec-ws", "legacy", p.Name()+"/model")
	if err != nil {
		t.Fatal(err)
	}
	id, found, err := turns.ResolveThreadForSession(t.Context(), legacy.ID)
	if err != nil || found || id != "" {
		t.Fatalf("legacy binding %q %v %v", id, found, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, _, err := turns.ResolveThreadForSession(ctx, legacy.ID); err == nil {
		t.Fatal("lookup failure downgraded to legacy")
	}
	runs := application.NewRunService(db)
	_, run, err := runs.Create(t.Context(), application.CreateRunRequest{Goal: "archived conversation", Profile: "review", WorkspaceID: "exec-ws", ModelRoute: p.Name() + "/model", Interactive: true})
	if err != nil {
		t.Fatal(err)
	}
	wrong, err := turns.SubmitThreadTurn(t.Context(), domain.InitialThreadID(run.ID), legacy.ID, "wrong session", "tui-wrong-source-operation", "", nil)
	if apperror.CodeOf(err) != apperror.CodeConflict || wrong.Submission.Message.ID != "" {
		t.Fatalf("unbound source was accepted: %+v err=%v", wrong, err)
	}
	if _, err := runs.Cancel(t.Context(), run.ID); err != nil {
		t.Fatal(err)
	}
	thread, err := db.GetThreadBySession(t.Context(), run.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.TransitionThread(t.Context(), thread.ID, domain.ThreadArchive, thread.Version, "test", time.Now()); err != nil {
		t.Fatal(err)
	}
	id, found, err = turns.ResolveThreadForSession(t.Context(), run.SessionID)
	if err != nil || !found || id != thread.ID {
		t.Fatalf("archived thread downgraded to legacy: %q %v %v", id, found, err)
	}
	blocked, err := turns.SubmitThreadTurn(t.Context(), id, run.SessionID, "do not send", "tui-archived-message-operation", "", nil)
	if apperror.CodeOf(err) != apperror.CodeFailedPrecondition || blocked.Submission.Message.ID != "" {
		t.Fatalf("archived submission=%+v err=%v", blocked, err)
	}
}

func TestTUIThreadInFlightEnterQueuesWithoutResumingApprovalWait(t *testing.T) {
	ctx := t.Context()
	a, provider, db := newExecContinueTestApp(t)
	runs := application.NewRunService(db)
	_, run, err := runs.Create(ctx, application.CreateRunRequest{
		Goal: "Preserve the approval gate", Profile: "review", WorkspaceID: "exec-ws",
		ModelRoute: provider.Name() + "/model", Interactive: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	run, err = runs.Start(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := run.Transition(domain.RunWaitingApproval, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	change, err := events.New(run.ID, run.MissionID, events.RunStatusChangedEvent, "tui_test", run.ID,
		map[string]any{"from": domain.RunRunning, "to": domain.RunWaitingApproval})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.TransitionRun(ctx, run, domain.RunRunning, change); err != nil {
		t.Fatal(err)
	}
	queued, err := a.newTUIThreadTurns().SubmitThreadTurn(ctx, domain.InitialThreadID(run.ID), run.SessionID,
		"after approval", "tui-approval-wait-operation", run.ID, nil)
	if err != nil || queued.Submission.Run.ID != run.ID || queued.Submission.Run.Status != domain.RunWaitingApproval ||
		queued.Submission.Message.Status != domain.OperatorSteeringPending || queued.Submission.SuccessorCreated ||
		queued.Execution != nil || queued.ExecutionStarted || queued.ModelCalled || queued.ToolCalled || len(provider.requests) != 0 {
		t.Fatalf("follow-up changed the approval wait: run=%s message=%s calls=%d err=%v",
			queued.Submission.Run.Status, queued.Submission.Message.Status, len(provider.requests), err)
	}
}

func TestTUIThreadInFlightEnterCannotRenewExhaustedRun(t *testing.T) {
	a, p, db := newExecContinueTestApp(t)
	_, run, err := application.NewRunService(db).Create(t.Context(), application.CreateRunRequest{
		Goal: "Only one turn", Profile: "review", WorkspaceID: "exec-ws", ModelRoute: p.Name() + "/model", Interactive: true,
		Budget: domain.Budget{MaxTurns: 1},
	})
	if err != nil {
		t.Fatal(err)
	}
	s := a.newTUIThreadTurns()
	threadID := domain.InitialThreadID(run.ID)
	if _, err := s.SubmitThreadTurn(t.Context(), threadID, run.SessionID, "Use the first turn", "normal-first-input-operation", "", nil); err != nil {
		t.Fatal(err)
	}
	blocked, err := s.SubmitThreadTurn(t.Context(), threadID, run.SessionID, "No renewed budget", "observed-second-input-operation", run.ID, nil)
	var rejected *application.ThreadMessageNotQueuedError
	if !errors.As(err, &rejected) || blocked.Submission.Message.ID != "" {
		t.Fatalf("budget bypass: %+v %v", blocked, err)
	}
	rows, err := db.ListRuns(t.Context(), domain.RunFilter{})
	if err != nil || len(rows) != 1 || rows[0].ID != run.ID || rows[0].Status != domain.RunRunning || len(p.requests) != 1 {
		t.Fatalf("budget or model calls changed: %+v calls=%d err=%v", rows, len(p.requests), err)
	}
}
