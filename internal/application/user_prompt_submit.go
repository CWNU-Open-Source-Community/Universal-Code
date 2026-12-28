package application

import (
	"context"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/hooks"
)

// A successor Run may not exist yet. The Thread's mission already identifies
// the workspace used by the Session and Run lifecycle boundaries.
func (s *ThreadService) checkPromptHook(ctx context.Context, request SubmitThreadMessageRequest, sourceSessionID string) error {
	if s.lifecycleHooks == nil {
		return nil
	}
	payload := hooks.UserPromptSubmitPayload{ThreadID: request.ThreadID, Content: request.Content}
	var missionID string
	if sourceSessionID != "" {
		// Resolve the original Session, even if another Run has since become
		// active. Do not infer the source from the current Thread projection.
		reader, ok := s.store.(SessionMessageSubmissionStore)
		if !ok {
			return apperror.New(apperror.CodeFailedPrecondition, "TUI Session lookup is unavailable")
		}
		run, found, err := reader.GetRunBySession(ctx, sourceSessionID)
		if err != nil {
			return apperror.Normalize(err)
		}
		if !found || run.SessionID != sourceSessionID {
			return apperror.New(apperror.CodeConflict, "TUI Session no longer identifies a Run")
		}
		thread, err := s.store.GetThreadByRun(ctx, run.ID)
		if err != nil {
			return apperror.Normalize(err)
		}
		if thread.ID != request.ThreadID || thread.MissionID != run.MissionID {
			return apperror.New(apperror.CodeConflict, "TUI Session does not belong to the selected Thread")
		}
		payload.SessionID, payload.RunID = run.SessionID, run.ID
		missionID = run.MissionID
	} else {
		thread, err := s.store.GetThread(ctx, request.ThreadID)
		if err != nil {
			return apperror.Normalize(err)
		}
		missionID = thread.MissionID
	}
	mission, err := s.store.GetMission(ctx, missionID)
	if err != nil {
		return apperror.Normalize(err)
	}
	return executeLifecycleBoundary(ctx, s.lifecycleHooks, hooks.UserPromptSubmit,
		payload.RunID, mission.WorkspaceID, hooks.BuildUserPromptSubmitPayload(payload))
}

// A committed submission has already passed the prompt boundary. Retries must
// recover its durable outcome even after the operator changes hook policy.
func (s *ThreadService) promptAlreadySubmitted(ctx context.Context, request SubmitThreadMessageRequest) (bool, error) {
	reader, ok := s.store.(interface {
		InspectThreadMessageIntent(context.Context, domain.ThreadMessageIntentRequest) (domain.ThreadMessageIntent, bool, error)
	})
	if !ok {
		return false, nil
	}
	intent, found, err := reader.InspectThreadMessageIntent(ctx, threadMessageIntentRequest(request))
	return found && intent.MessageID != "", err
}

func sessionPromptAlreadySubmitted(ctx context.Context, source any, sessionID, operationKey string) (bool, error) {
	if operationKey == "" {
		return false, nil
	}
	reader, ok := source.(interface {
		InspectOperatorSteeringOperation(context.Context, string, string) (domain.OperatorSteeringMessage, bool, error)
	})
	if !ok {
		return false, nil
	}
	_, found, err := reader.InspectOperatorSteeringOperation(ctx, sessionID, operationKey)
	return found, err
}
