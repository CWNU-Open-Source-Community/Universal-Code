package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

func toolFeedbackReason(response llm.ChatResponse, reason string) (string, error) {
	diagnostic := response.ToolRequestRejection
	if len(response.ToolCalls) == 0 || diagnostic == nil || !diagnostic.MatchesReceived(response.ToolCalls) {
		return "", apperror.New(apperror.CodeInvalidArgument,
			"tool feedback requires a diagnostic bound to the original nonempty batch")
	}
	reason = sanitizeSupervisorText(reason)
	if reason == "" {
		return "", apperror.New(apperror.CodeInvalidArgument, "tool feedback requires a reason")
	}
	if runes := []rune(reason); len(runes) > domain.MaxSupervisorToolFeedbackReasonChars {
		reason = string(runes[:domain.MaxSupervisorToolFeedbackReasonChars])
	}
	return reason, nil
}

// RecordSupervisorToolFeedback charges the received model response. It grants
// no tool authority and retains neither the raw batch nor its provider replay.
func (s *SQLiteStore) RecordSupervisorToolFeedback(ctx context.Context, checkpoint domain.SupervisorCheckpoint,
	attempt llm.ModelAttempt, response llm.ChatResponse, reason string,
) (domain.SupervisorCheckpoint, error) {
	reason, err := toolFeedbackReason(response, reason)
	if err != nil {
		return domain.SupervisorCheckpoint{}, err
	}
	attempt = sanitizeModelAttempt(attempt)
	payload, err := supervisorModelCompletionPayload(checkpoint, attempt, response.Usage, len(response.ToolCalls))
	if err != nil {
		return domain.SupervisorCheckpoint{}, err
	}
	payload["tool_feedback"] = reason
	return s.recordSupervisorModelTerminal(ctx, checkpoint, attempt, events.ModelCompletedEvent, payload,
		supervisorModelTerminalOptions{Usage: &response.Usage, RejectedToolRequest: response.ToolRequestRejection})
}

func requireSupervisorToolFeedbackSourceTx(ctx context.Context, tx *sql.Tx,
	checkpoint domain.SupervisorCheckpoint, attempt llm.ModelAttempt,
) error {
	number, kind, err := latestSupervisorPrimaryModelTx(ctx, tx, checkpoint)
	if err != nil {
		return err
	}
	if number != attempt.Number || kind != events.ModelStartedEvent {
		return apperror.New(apperror.CodeConflict, "tool feedback must resolve the current model request")
	}
	var rounds, completed int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*),COUNT(completed_at) FROM run_supervisor_tool_rounds
		WHERE run_id=? AND turn=? AND attempt_id=?`, checkpoint.RunID, checkpoint.NextTurn, checkpoint.AttemptID).
		Scan(&rounds, &completed); err != nil {
		return err
	}
	if rounds != attempt.ToolRound || completed != rounds {
		return apperror.New(apperror.CodeFailedPrecondition, "tool feedback requires the current completed tool round")
	}
	return nil
}

// A legacy tool repair can reach the segment limit without executing its
// correction. Only a fresh decision after feedback in that repair may close
// the segment. Neither the original failure nor a feedback receipt is a result.
func requireSupervisorToolRepairBoundaryTx(ctx context.Context, tx *sql.Tx, checkpoint domain.SupervisorCheckpoint,
	attempt llm.ModelAttempt, rejectedRound int,
) error {
	denied := apperror.New(apperror.CodeInvalidArgument,
		"tool request repair requires a corrected tool batch result before a text-only completion")
	if attempt.ToolRound != rejectedRound || attempt.Purpose != "" {
		return denied
	}
	var rejected int
	var inRepair bool
	err := tx.QueryRowContext(ctx, `SELECT COUNT(DISTINCT d.model_attempt),
		COALESCE(MAX(json_extract(e.payload_json,'$.protocol_repair')=1 AND json_extract(e.payload_json,'$.tool_round')=?),0)
		FROM run_supervisor_tool_rejections d JOIN run_events e ON e.run_id=d.run_id
		AND e.source='model_gateway' AND e.type=? AND e.subject_id=?||d.model_attempt
		WHERE d.run_id=? AND d.turn=? AND d.attempt_id=? AND d.model_attempt<?
		AND json_extract(e.payload_json,'$.attempt_id')=d.attempt_id AND json_extract(e.payload_json,'$.turn')=d.turn
		AND json_extract(e.payload_json,'$.model_attempt')=d.model_attempt
		AND json_type(e.payload_json,'$.tool_feedback')='text' AND length(json_extract(e.payload_json,'$.tool_feedback'))>0
		AND json_extract(e.payload_json,'$.tool_call_count')=json_extract(d.diagnostic_json,'$.call_count')`,
		rejectedRound, events.ModelCompletedEvent, supervisorModelSubjectPrefix(checkpoint),
		checkpoint.RunID, checkpoint.NextTurn, checkpoint.AttemptID, attempt.Number).Scan(&rejected, &inRepair)
	if err != nil {
		return err
	}
	if !inRepair {
		return denied
	}
	native, err := supervisorNativeToolRoundCountTx(ctx, tx, checkpoint, true)
	if err != nil {
		return err
	}
	if native+rejected < domain.MaxSupervisorToolRounds {
		return denied
	}
	return requireSupervisorToolFeedbackSourceTx(ctx, tx, checkpoint, attempt)
}

// SupervisorToolFeedback reads only the latest bounded guidance and aggregate
// counts. Rejected batches are not inserted into the executable tool history.
func (s *SQLiteStore) SupervisorToolFeedback(ctx context.Context, checkpoint domain.SupervisorCheckpoint) (domain.SupervisorToolFeedback, error) {
	var feedback domain.SupervisorToolFeedback
	if err := checkpoint.Validate(); err != nil {
		return feedback, err
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return feedback, err
	}
	defer tx.Rollback()
	if _, _, err = requireActiveSupervisorAttemptTx(ctx, tx, checkpoint); err != nil {
		return feedback, err
	}
	row := tx.QueryRowContext(ctx, `SELECT json_extract(payload_json,'$.model_attempt'),
		json_extract(payload_json,'$.tool_round'),json_extract(payload_json,'$.tool_feedback'),
		COUNT(*) OVER (),SUM(json_extract(payload_json,'$.tool_call_count')) OVER (),
		COUNT(*) OVER (PARTITION BY json_extract(payload_json,'$.tool_round'))
		FROM run_events WHERE run_id=? AND source='model_gateway' AND type=?
		AND json_extract(payload_json,'$.turn')=? AND json_extract(payload_json,'$.attempt_id')=?
		AND json_type(payload_json,'$.tool_feedback') IS NOT NULL ORDER BY sequence DESC LIMIT 1`,
		checkpoint.RunID, events.ModelCompletedEvent, checkpoint.NextTurn, checkpoint.AttemptID)
	feedback, err = scanToolFeedback(row, domain.MaxSupervisorExecutionRounds)
	if err != nil {
		return domain.SupervisorToolFeedback{}, err
	}
	return feedback, tx.Commit()
}

func scanToolFeedback(row scanner, maxRounds int) (domain.SupervisorToolFeedback, error) {
	var feedback domain.SupervisorToolFeedback
	err := row.Scan(&feedback.ModelAttempt, &feedback.ToolRound, &feedback.Reason,
		&feedback.RejectedRounds, &feedback.RejectedCalls, &feedback.Consecutive)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.SupervisorToolFeedback{}, nil
	}
	if err != nil {
		return domain.SupervisorToolFeedback{}, err
	}
	if feedback.ModelAttempt <= 0 || feedback.ToolRound < 0 || feedback.ToolRound > maxRounds ||
		feedback.RejectedCalls < feedback.RejectedRounds || strings.TrimSpace(feedback.Reason) == "" ||
		utf8.RuneCountInString(feedback.Reason) > domain.MaxSupervisorToolFeedbackReasonChars {
		return domain.SupervisorToolFeedback{}, apperror.New(apperror.CodeFailedPrecondition, "invalid durable tool feedback")
	}
	return feedback, nil
}
