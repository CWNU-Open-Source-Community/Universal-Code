package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
)

// AdvanceSupervisorToolSegment checkpoints a full segment of settled tool work.
// No model has answered the user yet. The completion event binds the actual
// input and tool ledger, with no assistant message, policy decision or usage.
// A false result leaves the original attempt open for a lifecycle decision.
func (s *SQLiteStore) AdvanceSupervisorToolSegment(ctx context.Context, cp domain.SupervisorCheckpoint) (domain.SupervisorCheckpoint, session.Message, bool, error) {
	var empty session.Message
	if err := cp.Validate(); err != nil {
		return cp, empty, false, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return cp, empty, false, err
	}
	defer func() { _ = tx.Rollback() }()
	run, current, err := requireActiveSupervisorAttemptTx(ctx, tx, cp)
	if err != nil {
		return cp, empty, false, err
	}
	if err := lockRunningRunForSteeringTx(ctx, tx, run.ID); err != nil {
		return cp, empty, false, err
	}
	if !run.Config.Interactive || current.RepairPhase != domain.ProtocolRepairNone ||
		current.PendingInput == "" || current.PendingInput != cp.PendingInput ||
		current.PendingImageCount != 0 || current.PendingAttachmentCount != 0 {
		return cp, empty, false, nil
	}
	mode, err := getCurrentRunModeSnapshot(ctx, tx, run.ID)
	if err != nil || mode.Surface != domain.ExecutionSurfaceCode || mode.Phase != domain.ExecutionPhaseDeliver {
		return cp, empty, false, err
	}
	thread, err := scanThread(tx.QueryRowContext(ctx, threadSelect+` WHERE id=(SELECT thread_id FROM thread_runs WHERE run_id=?)`, run.ID))
	if err != nil || thread.Status != domain.ThreadActive || thread.ActiveRunID != run.ID || thread.MissionID != run.MissionID {
		return cp, empty, false, err
	}
	root, found, err := getRootAgentTx(ctx, tx, run.ID)
	if err != nil {
		return cp, empty, false, err
	}
	if !found || root.Status != domain.AgentRunning || root.ActiveAttemptID != cp.AttemptID {
		return cp, empty, false, apperror.New(apperror.CodeConflict, "root agent is not bound to the current tool segment")
	}
	if seq, err := midturnSteeringSequenceTx(ctx, tx, run.ID, cp.AttemptID); err != nil || seq != 0 {
		return cp, empty, false, err
	}
	if settled, err := supervisorSegmentSettledTx(ctx, tx, current); err != nil || !settled {
		return cp, empty, false, err
	}
	if err := requireLatestSupervisorModelSteeringCurrentTx(ctx, tx, current); err != nil {
		return cp, empty, false, err
	}
	message, handoffID, err := prepareSupervisorToolBoundaryTx(ctx, tx, run, current, false)
	if err != nil || handoffID == "" || message.Status != domain.OperatorSteeringPending {
		return cp, empty, false, err
	}

	now := time.Now().UTC()
	// Noninteractive producers can use the same Code Thread facade.
	// Keep their existing guard; only a verified operator input is exempt.
	if !domain.IsInteractiveThreadOperator(message.RequestedBy) {
		action := domain.RootAction{Version: domain.RootLifecycleVersion, Kind: domain.RootActionContinue, Message: "Continue the current tool segment."}
		action, err = evaluateSupervisorProgressTx(ctx, tx, run, current, action, action.Kind, now)
		if err != nil || action.Kind != domain.RootActionContinue {
			return cp, empty, false, err
		}
	}
	user, err := saveSupervisorOperatorInputTx(ctx, tx, run, current)
	if err != nil || user.Provenance.SourceKind != session.SourceOperatorMessage {
		return cp, empty, false, err
	}
	id, superseded, err := supersedeOperatorSteeringDeliveryTx(ctx, tx, run, current, now)
	if err != nil {
		return cp, empty, false, err
	}
	if !superseded || id != message.ID {
		return cp, empty, false, apperror.New(apperror.CodeConflict, "tool segment lost its prepared operator input")
	}
	if err := saveSupervisorToolContextTx(ctx, tx, run, current); err != nil {
		return cp, empty, false, err
	}
	inbox, err := commitRootInboxContextTx(ctx, tx, run, root, current, now)
	if err != nil {
		return cp, empty, false, err
	}
	if err := appendSupervisorEventTx(ctx, tx, run, events.AgentTurnCompletedEvent, "run_supervisor", cp.AttemptID, map[string]any{
		"agent_id": root.ID, "turn": cp.NextTurn, "attempt_id": cp.AttemptID, "user_message_id": user.ID,
		"lifecycle_action": domain.RootActionContinue, "tool_round_boundary": true, "host_scheduled": true,
		"operator_message_id": message.ID, "handoff_operation_id": handoffID, "inbox_messages_committed": inbox,
	}); err != nil {
		return cp, empty, false, err
	}

	mission, err := getRunMissionBindingTx(ctx, tx, run.ID)
	if err != nil {
		return cp, empty, false, err
	}
	if _, _, changed, err := syncRootAgentTx(ctx, tx, run, mission, rootAgentProjection{
		Status: domain.AgentReady, TurnsUsed: int64(current.NextTurn), TokensUsed: current.TotalTokens,
	}, now); err != nil {
		return cp, empty, false, err
	} else if changed {
		if _, err := createAgentGraphSnapshotTx(ctx, tx, run); err != nil {
			return cp, empty, false, err
		}
	}
	current.NextTurn++
	current.UpdatedAt = now
	next, err := startSupervisorToolBoundaryTx(ctx, tx, run, mission, current, message, "")
	if err != nil {
		return cp, empty, false, err
	}
	if err := appendSupervisorEventTx(ctx, tx, run, events.SupervisorCheckpointedEvent, "run_supervisor", run.ID, map[string]any{
		"phase": next.Phase, "next_turn": next.NextTurn, "completed_turn": cp.NextTurn,
		"input_tokens": next.InputTokens, "output_tokens": next.OutputTokens,
		"total_tokens": next.TotalTokens, "execution_millis": next.ExecutionMillis,
	}); err != nil {
		return cp, empty, false, err
	}
	if err := tx.Commit(); err != nil {
		return cp, empty, false, err
	}
	return next, user, true, nil
}

// Only settled native rounds can be carried. A rejected proposal consumes
// a slot but contributes no pair. Require a subsequent completed batch at
// the same tool-round position for each rejection before moving on.
func supervisorSegmentSettledTx(ctx context.Context, tx *sql.Tx, cp domain.SupervisorCheckpoint) (bool, error) {
	rounds, err := supervisorNativeToolRoundCountTx(ctx, tx, cp, true)
	if err != nil || rounds == 0 || rounds > domain.MaxSupervisorToolRounds {
		return false, err
	}
	var rejected, corrected int
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*),COUNT(r.model_attempt)
		FROM run_supervisor_tool_rejections d LEFT JOIN run_events e ON e.run_id=d.run_id
		AND e.source='model_gateway' AND e.type=? AND e.subject_id=?||d.model_attempt
		AND json_extract(e.payload_json,'$.attempt_id')=d.attempt_id AND json_extract(e.payload_json,'$.turn')=d.turn
		AND json_extract(e.payload_json,'$.model_attempt')=d.model_attempt
		AND json_extract(e.payload_json,'$.protocol_repair')=0
		AND json_type(e.payload_json,'$.tool_feedback')='text' AND length(json_extract(e.payload_json,'$.tool_feedback'))>0
		AND json_extract(e.payload_json,'$.tool_call_count')=json_extract(d.diagnostic_json,'$.call_count')
		LEFT JOIN run_supervisor_tool_rounds r ON r.run_id=d.run_id AND r.turn=d.turn AND r.attempt_id=d.attempt_id
		AND r.round=json_extract(e.payload_json,'$.tool_round')+1 AND r.model_attempt>d.model_attempt
		AND r.completed_at IS NOT NULL
		WHERE d.run_id=? AND d.turn=? AND d.attempt_id=?`,
		events.ModelCompletedEvent, supervisorModelSubjectPrefix(cp), cp.RunID, cp.NextTurn, cp.AttemptID).Scan(&rejected, &corrected)
	if err != nil || rejected != corrected || rounds+rejected != domain.MaxSupervisorToolRounds {
		return false, err
	}
	latest, kind, err := latestSupervisorPrimaryModelTx(ctx, tx, cp)
	if err != nil || kind != events.ModelCompletedEvent {
		return false, err
	}
	var total, matched, last int
	err = tx.QueryRowContext(ctx, `SELECT COUNT(*),COUNT(e.sequence),MAX(r.model_attempt)
		FROM run_supervisor_tool_rounds r LEFT JOIN run_events e ON
		e.run_id=r.run_id AND e.type=? AND e.source='model_gateway' AND e.subject_id=?||r.model_attempt
		AND json_extract(e.payload_json,'$.attempt_id')=r.attempt_id AND json_extract(e.payload_json,'$.turn')=r.turn
		AND json_extract(e.payload_json,'$.model_attempt')=r.model_attempt
		AND json_extract(e.payload_json,'$.tool_round')=r.round-1
		AND json_extract(e.payload_json,'$.protocol_repair')=0 AND json_type(e.payload_json,'$.tool_feedback') IS NULL
		AND json_extract(e.payload_json,'$.tool_call_count')=(SELECT COUNT(*) FROM run_supervisor_tool_calls c
			WHERE c.run_id=r.run_id AND c.turn=r.turn AND c.attempt_id=r.attempt_id AND c.round=r.round
			AND c.model_attempt=r.model_attempt AND c.status!='pending' AND c.completed_at IS NOT NULL)
		WHERE r.run_id=? AND r.turn=? AND r.attempt_id=?`,
		events.ModelCompletedEvent, supervisorModelSubjectPrefix(cp), cp.RunID, cp.NextTurn, cp.AttemptID).Scan(&total, &matched, &last)
	return total == rounds && matched == rounds && last == latest, err
}
