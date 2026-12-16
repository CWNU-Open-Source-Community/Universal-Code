package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

// RecordSpecialistToolFeedback takes a successful provider response. The
// Specialist ledger records its invalid proposal as a failed preflight since
// completed actions require a policy decision and may write Session messages.
func (s *SQLiteStore) RecordSpecialistToolFeedback(ctx context.Context, ref domain.AgentAttemptRef,
	model llm.ModelAttempt, response llm.ChatResponse, reason string,
) (domain.AgentAttempt, error) {
	reason, err := toolFeedbackReason(response, reason)
	if err != nil {
		return domain.AgentAttempt{}, err
	}
	model = sanitizeModelAttempt(model)
	if err := validateSpecialistModelIdentity(model); err != nil {
		return domain.AgentAttempt{}, err
	}
	if err := model.ValidateCompleted(); err != nil {
		return domain.AgentAttempt{}, apperror.Wrap(apperror.CodeInvalidArgument, "invalid Specialist feedback source", err)
	}
	if model.ProtocolRepair != 0 || model.ToolRound >= domain.MaxSpecialistToolRounds || model.RetryPlanned || model.RetryAfter != 0 {
		return domain.AgentAttempt{}, apperror.New(apperror.CodeFailedPrecondition, "Specialist feedback requires a native tool request")
	}
	if err := response.Usage.Validate(); err != nil {
		return domain.AgentAttempt{}, apperror.Wrap(apperror.CodeFailedPrecondition, "invalid Specialist feedback usage", err)
	}
	model.Outcome, model.ErrorText = llm.OutcomeInvalidResponse, reason
	return s.recordSpecialistModelTerminal(ctx, ref, model, specialistModelTerminal{
		status: "failed", usage: &response.Usage,
		toolRejection: response.ToolRequestRejection, rejectedCalls: len(response.ToolCalls),
	})
}

func requireSpecialistToolFeedbackReplayTx(ctx context.Context, tx *sql.Tx, attemptID string,
	model llm.ModelAttempt, terminal specialistModelTerminal, savedReason string, savedCount int,
) error {
	diagnostic := terminal.toolRejection
	if savedReason == "" && diagnostic == nil {
		return nil
	}
	conflict := apperror.New(apperror.CodeConflict, "Specialist tool feedback replay differs from its durable record")
	if diagnostic == nil || savedReason != model.ErrorText || savedCount != terminal.rejectedCalls {
		return conflict
	}
	var raw, digest string
	err := tx.QueryRowContext(ctx, `SELECT diagnostic_json,diagnostic_sha256 FROM specialist_tool_feedback
		WHERE agent_attempt_id=? AND model_attempt=?`, attemptID, model.Number).Scan(&raw, &digest)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err != nil || raw != string(diagnostic.DiagnosticJSON()) || digest != diagnostic.DiagnosticSHA256() {
		return conflict
	}
	return nil
}

func (s *SQLiteStore) SpecialistToolFeedback(ctx context.Context, ref domain.AgentAttemptRef) (domain.SupervisorToolFeedback, error) {
	ref = normalizeAgentAttemptRef(ref)
	if err := ref.Validate(); err != nil {
		return domain.SupervisorToolFeedback{}, err
	}
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return domain.SupervisorToolFeedback{}, err
	}
	defer tx.Rollback()
	if _, _, _, err := loadActiveAgentAttemptTx(ctx, tx, ref); err != nil {
		return domain.SupervisorToolFeedback{}, err
	}
	row := tx.QueryRowContext(ctx, `SELECT f.model_attempt,c.tool_round,c.error_text,
		COUNT(*) OVER (),SUM(json_extract(f.diagnostic_json,'$.call_count')) OVER (),
		COUNT(*) OVER (PARTITION BY c.tool_round)
		FROM specialist_tool_feedback f JOIN specialist_model_calls c
		ON c.agent_attempt_id=f.agent_attempt_id AND c.model_attempt_number=f.model_attempt
		WHERE f.agent_attempt_id=? ORDER BY f.model_attempt DESC LIMIT 1`, ref.AttemptID)
	feedback, err := scanToolFeedback(row, domain.MaxSpecialistToolRounds)
	if err != nil {
		return domain.SupervisorToolFeedback{}, err
	}
	return feedback, tx.Commit()
}
