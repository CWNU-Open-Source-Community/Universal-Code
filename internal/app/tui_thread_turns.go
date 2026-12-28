package app

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

type tuiThreadTurns struct {
	db    *store.SQLiteStore
	turns *application.ThreadTurnService
}

// The picker and every model in this invocation share one foreground turn
// owner, including its queue. A TUI invocation grants no new capabilities.
func (a *App) newTUIThreadTurns() *tuiThreadTurns {
	deps := application.RunRuntimeDependencies{
		ActiveCalls: a.calls, CodeIntel: a.codeIntel, LifecycleHooks: a.newLifecycleHookEngine(),
	}
	turns := application.NewThreadTurnServiceWithExecutionCapabilities(a.store,
		application.NewRunLifecycleControlService(a.store).WithLifecycleHooks(deps.LifecycleHooks),
		application.NewRunExecutionHandoffWithRuntime(a.store, a.router, a.checker, deps),
		deps.ExecutionCapabilities).WithLifecycleHooks(deps.LifecycleHooks)
	if a.models != nil {
		turns.WithModelRouteRegistry(a.models)
	}
	return &tuiThreadTurns{db: a.store, turns: turns}
}

func (t *tuiThreadTurns) ResolveThreadForSession(ctx context.Context, sessionID string) (string, bool, error) {
	thread, err := t.db.GetThreadBySession(ctx, sessionID)
	if err != nil {
		// A joined metadata lookup can fail *after* the Thread row was read.
		// Only a genuinely absent binding may fall back to plain Session chat.
		if thread.ID == "" && errors.Is(err, sql.ErrNoRows) {
			return "", false, nil
		}
		return "", false, apperror.Normalize(err)
	}
	return thread.ID, true, nil
}

func (t *tuiThreadTurns) SubmitThreadTurn(ctx context.Context, threadID, sessionID, content, key, observedRunID string,
	onAccepted func(application.SubmitThreadMessageResult),
) (application.ExecuteThreadTurnResult, error) {
	if !domain.ValidAgentID(sessionID) {
		return application.ExecuteThreadTurnResult{}, apperror.New(apperror.CodeInvalidArgument, "a source TUI Session is required")
	}
	request := application.ExecuteThreadTurnRequest{Version: domain.ThreadMessageProtocolVersion,
		ObservedRunID: observedRunID, ThreadID: threadID, Content: content, OperationKey: key, RequestedBy: "tui_operator"}
	result, err := t.turns.Execute(ctx, request.WithTerminalSubmission(sessionID, onAccepted))
	if err == nil || result.Submission.Message.ID != "" {
		return result, err
	}
	// A later projection/read can fail after the transaction committed. Look
	// only for this exact immutable intent; never retry execution to find out.
	checkCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second)
	defer cancel()
	intent, ok, readErr := t.db.InspectThreadMessageIntent(checkCtx, domain.ThreadMessageIntentRequest{
		ObservedRunID: observedRunID, ThreadID: threadID, Content: content, OperationKey: key, RequestedBy: request.RequestedBy,
	})
	if readErr != nil || !ok || intent.MessageID == "" {
		return result, err
	}
	msg, readErr := t.db.GetOperatorSteering(checkCtx, intent.MessageID)
	if readErr != nil {
		return result, err
	}
	boundThread, readErr := t.db.GetThreadBySession(checkCtx, msg.SessionID)
	if readErr != nil || boundThread.ID != threadID || msg.RunID != intent.RunID {
		return result, err
	}
	run, readErr := t.db.GetRun(checkCtx, msg.RunID)
	if readErr != nil || run.SessionID != msg.SessionID || run.MissionID != boundThread.MissionID {
		return result, err
	}
	sess, readErr := t.db.GetSession(checkCtx, msg.SessionID)
	if readErr != nil {
		return result, err
	}
	result.Submission = application.SubmitThreadMessageResult{
		Thread: boundThread, Run: run, Session: sess, Message: msg, Replayed: true,
	}
	return result, err
}
