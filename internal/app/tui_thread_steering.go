package app

import (
	"context"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/redact"
)

const tuiSteeringActor = "tui_operator"
const tuiRetractionReason = "Withdraw queued TUI input"

func (t *tuiThreadTurns) checkSteeringScope(ctx context.Context, threadID, sessionID, runID string) error {
	if !domain.ValidAgentID(threadID) || !domain.ValidAgentID(sessionID) || !domain.ValidAgentID(runID) {
		return apperror.New(apperror.CodeInvalidArgument, "an exact Thread, Session and Run are required")
	}
	thread, err := t.db.GetThreadBySession(ctx, sessionID)
	if err != nil {
		return apperror.Normalize(err)
	}
	run, found, err := t.db.GetRunBySession(ctx, sessionID)
	if err != nil {
		return apperror.Normalize(err)
	}
	if !found || thread.ID != threadID || run.ID != runID || run.MissionID != thread.MissionID || run.SessionID != sessionID {
		return apperror.New(apperror.CodeConflict, "the selected message scope does not match this Thread")
	}
	return nil
}

func (t *tuiThreadTurns) SubmitCurrentThreadSteering(ctx context.Context, threadID, sessionID, runID, attemptID, content, key string) (domain.OperatorSteeringMessage, error) {
	if err := t.checkSteeringScope(ctx, threadID, sessionID, runID); err != nil {
		return domain.OperatorSteeringMessage{}, err
	}
	result, err := t.turns.SubmitCurrentSteering(ctx, application.SubmitSessionMessageRequest{
		Version: domain.SessionMessageSubmissionProtocolVersion, SessionID: sessionID, Content: content,
		RequestedBy: tuiSteeringActor, OperationKey: key, DeliveryMode: domain.OperatorSteeringCurrentTurn,
		CurrentTarget: &domain.CurrentSteeringTarget{ThreadID: threadID, RunID: runID, AttemptID: attemptID},
	})
	return result.Message, err
}

// A read-only operation lookup. Key presence alone is insufficient: another
// submission or an edited queue item must never acknowledge a different draft.
func (t *tuiThreadTurns) InspectCurrentThreadSteering(ctx context.Context, threadID, sessionID, runID, attemptID, content, key string) (domain.OperatorSteeringMessage, bool, error) {
	if err := t.checkSteeringScope(ctx, threadID, sessionID, runID); err != nil {
		return domain.OperatorSteeringMessage{}, false, err
	}
	original, err := domain.NormalizeOperatorSteeringContent(content)
	if err != nil {
		return domain.OperatorSteeringMessage{}, false, err
	}
	original, err = domain.NormalizeOperatorSteeringContent(redact.String(original))
	if err != nil {
		return domain.OperatorSteeringMessage{}, false, err
	}
	msg, found, err := t.db.InspectOperatorSteeringOperation(ctx, sessionID, key)
	if err != nil || !found {
		return domain.OperatorSteeringMessage{}, false, err
	}
	if msg.SessionID != sessionID || msg.RunID != runID || msg.TargetAttemptID != attemptID || msg.RequestedBy != tuiSteeringActor || msg.DeliveryMode != domain.OperatorSteeringCurrentTurn || msg.OriginalContentSHA256 != domain.OperatorSteeringContentSHA256(original) {
		return domain.OperatorSteeringMessage{}, false, apperror.New(apperror.CodeConflict, "the receipt belongs to a different correction")
	}
	return msg, true, nil
}

func (t *tuiThreadTurns) InspectThreadSteering(ctx context.Context, threadID, sessionID, runID, messageID string) (domain.OperatorSteeringMessage, error) {
	if err := t.checkSteeringScope(ctx, threadID, sessionID, runID); err != nil {
		return domain.OperatorSteeringMessage{}, err
	}
	msg, err := t.db.GetOperatorSteering(ctx, messageID)
	if err != nil {
		return domain.OperatorSteeringMessage{}, apperror.Normalize(err)
	}
	if msg.ID != messageID || msg.SessionID != sessionID || msg.RunID != runID || msg.RequestedBy != tuiSteeringActor {
		return domain.OperatorSteeringMessage{}, apperror.New(apperror.CodeConflict, "not a TUI operator message in the selected Thread")
	}
	return msg, nil
}

func (t *tuiThreadTurns) RetractThreadSteering(ctx context.Context, threadID, sessionID, runID, messageID, key string) (domain.OperatorSteeringMessage, error) {
	if _, err := t.InspectThreadSteering(ctx, threadID, sessionID, runID, messageID); err != nil {
		return domain.OperatorSteeringMessage{}, err
	}
	r, err := application.NewSessionSteeringCancellationService(t.db).Cancel(ctx, application.CancelSessionSteeringRequest{
		Version: domain.SessionSteeringCancellationProtocolVersion, SessionID: sessionID, MessageID: messageID, OperationKey: key, RequestedBy: tuiSteeringActor, Reason: tuiRetractionReason,
	})
	if err != nil {
		// Return the observed delivery state when known, not a positive receipt for
		// our cancellation. Failed reads and timeouts remain unknown.
		latest, _ := t.InspectThreadSteering(ctx, threadID, sessionID, runID, messageID)
		if latest.Status == domain.OperatorSteeringPending && !latest.Prepared {
			return domain.OperatorSteeringMessage{}, err
		}
		return latest, err
	}
	return r.Message, nil
}

func (t *tuiThreadTurns) InspectThreadRetraction(ctx context.Context, threadID, sessionID, runID, messageID, key string) (domain.OperatorSteeringMessage, bool, error) {
	msg, err := t.InspectThreadSteering(ctx, threadID, sessionID, runID, messageID)
	if err != nil {
		return domain.OperatorSteeringMessage{}, false, err
	}
	r, err := t.db.InspectOperatorSteeringCancellation(ctx, sessionID, messageID, key, tuiSteeringActor)
	if err != nil {
		return domain.OperatorSteeringMessage{}, false, err
	}
	// Observe again if cancellation landed between the scope check and receipt read.
	if r.State == domain.OperatorSteeringCancellationSealed && msg.Status != domain.OperatorSteeringCancelled {
		msg, err = t.InspectThreadSteering(ctx, threadID, sessionID, runID, messageID)
		if err != nil {
			return domain.OperatorSteeringMessage{}, false, err
		}
	}
	if r.State != domain.OperatorSteeringCancellationSealed {
		if msg.Status == domain.OperatorSteeringPending && !msg.Prepared {
			return domain.OperatorSteeringMessage{}, false, nil
		}
		return msg, false, nil
	}
	if r.Receipt == nil || r.Receipt.RunID != runID || r.Receipt.Kind != domain.OperatorSteeringCancellationOperator || r.Receipt.ReasonSHA256 != domain.OperatorSteeringContentSHA256(tuiRetractionReason) || msg.Status != domain.OperatorSteeringCancelled {
		return msg, false, apperror.New(apperror.CodeConflict, "the cancellation receipt does not match this withdrawal")
	}
	return msg, true, nil
}
