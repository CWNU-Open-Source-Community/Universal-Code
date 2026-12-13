package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runmutation"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

var sessionGoalSchema = []string{
	`CREATE TABLE session_goals (
		thread_id TEXT NOT NULL REFERENCES threads(id) ON DELETE CASCADE,
		workspace_id TEXT NOT NULL,
		objective TEXT NOT NULL CHECK(length(objective)>0),
		status TEXT NOT NULL CHECK(status IN ('active','paused','blocked','completed','cancelled')),
		progress TEXT NOT NULL DEFAULT '',
		version INTEGER NOT NULL CHECK(version>0),
		PRIMARY KEY(thread_id,workspace_id)
	)`,
	`CREATE TABLE session_goal_operations (
		operation_key_digest TEXT PRIMARY KEY,
		invocation_id TEXT NOT NULL UNIQUE REFERENCES run_tool_calls(id) ON DELETE CASCADE,
		request_fingerprint TEXT NOT NULL,
		result_json TEXT NOT NULL CHECK(json_valid(result_json))
	)`,
}

type sessionGoalQuery interface {
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func currentSessionGoal(ctx context.Context, db sessionGoalQuery, runID string) (*domain.SessionGoal, error) {
	var goal domain.SessionGoal
	err := db.QueryRowContext(ctx, `SELECT g.objective,g.status,g.progress,g.version
		FROM threads t JOIN session_goals g ON g.thread_id=t.id AND g.workspace_id=t.workspace_id
		WHERE t.status='active' AND t.active_run_id=?`, runID).
		Scan(&goal.Objective, &goal.Status, &goal.Progress, &goal.Version)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &goal, nil
}

func (s *SQLiteStore) GetSessionGoal(ctx context.Context, runID string) (*domain.SessionGoal, error) {
	return currentSessionGoal(ctx, s.db, runID)
}

func sessionGoalCanContinueTx(ctx context.Context, tx *sql.Tx, cp domain.SupervisorCheckpoint) (bool, error) {
	goal, err := currentSessionGoal(ctx, tx, cp.RunID)
	if err != nil || goal == nil || goal.Status != "active" {
		return false, err
	}
	mode, err := getCurrentRunModeSnapshot(ctx, tx, cp.RunID)
	if err != nil || mode.Surface != domain.ExecutionSurfaceCode || mode.Phase != domain.ExecutionPhaseDeliver {
		return false, err
	}
	pending, err := pendingOperatorSteeringAfterCurrentTx(ctx, tx, cp)
	if err != nil || pending > 0 {
		return false, err
	}
	var blocked bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM tool_approvals WHERE run_id=? AND status='pending')
		OR EXISTS(SELECT 1 FROM run_supervisor_tool_calls c WHERE c.run_id=? AND c.tool_name='ask_user'
		AND c.status='completed' AND NOT EXISTS(SELECT 1 FROM thread_question_replies q WHERE q.run_id=c.run_id
		AND q.turn=c.turn AND q.attempt_id=c.attempt_id AND q.round=c.round))`, cp.RunID, cp.RunID).Scan(&blocked)
	return !blocked, err
}

func (s *SQLiteStore) ExecuteSessionGoal(ctx context.Context, call toolgateway.ToolCall) (json.RawMessage, error) {
	if call.Name != toolgateway.SessionGoalTool || call.OperationKey == "" || call.RequestedBy != "run_supervisor" {
		return nil, apperror.New(apperror.CodeInvalidArgument, "session goal requires a root model operation")
	}
	payload, err := toolgateway.NormalizeSessionGoalPayload(call.Name, call.Payload)
	if err != nil {
		return nil, err
	}
	var p toolgateway.SessionGoalInput
	if err := json.Unmarshal(payload, &p); err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	missionID, err := requireChargedMemorySessionTx(ctx, tx, call)
	if err != nil {
		return nil, err
	}
	if err := requireRootMemoryCallTx(ctx, tx, call); err != nil {
		return nil, err
	}
	mode, err := getCurrentRunModeSnapshot(ctx, tx, call.RunID)
	if err != nil {
		return nil, err
	}
	if mode.Surface != domain.ExecutionSurfaceCode {
		return nil, apperror.New(apperror.CodePolicyDenied, "session goals require a Code chat")
	}
	var threadID string
	err = tx.QueryRowContext(ctx, `SELECT t.id FROM threads t JOIN runs r ON r.id=t.active_run_id
		WHERE t.status='active' AND r.id=? AND t.mission_id=? AND t.workspace_id=? AND r.session_id=?`,
		call.RunID, missionID, call.WorkspaceID, call.SessionID).Scan(&threadID)
	if err != nil {
		return nil, err
	}
	current, err := currentSessionGoal(ctx, tx, call.RunID)
	if err != nil {
		return nil, err
	}
	encode := func(goal *domain.SessionGoal) (json.RawMessage, error) {
		return json.Marshal(struct {
			Goal *domain.SessionGoal `json:"goal"`
		}{goal})
	}
	if p.Action == "get" {
		raw, err := encode(current)
		if err != nil {
			return nil, err
		}
		return raw, tx.Commit()
	}
	key := runmutation.OperationKeyDigest(string(call.Name), call.RunID, call.OperationKey)
	fingerprint := runmutation.Fingerprint("session_goal.v1", threadID, call.WorkspaceID, call.AgentID, string(payload))
	var previousFingerprint, previousResult string
	err = tx.QueryRowContext(ctx, `SELECT request_fingerprint,result_json FROM session_goal_operations WHERE operation_key_digest=?`, key).
		Scan(&previousFingerprint, &previousResult)
	if err == nil {
		if fingerprint != previousFingerprint {
			return nil, apperror.New(apperror.CodeConflict, "goal operation key already has different intent")
		}
		return json.RawMessage(previousResult), tx.Commit()
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	goal := domain.SessionGoal{}
	if current != nil {
		goal = *current
	}
	if goal.Version != *p.ExpectedVersion {
		return nil, apperror.New(apperror.CodeConflict, "session goal version changed; read it again")
	}
	terminal := goal.Status == "completed" || goal.Status == "cancelled"
	if p.Action == "create" {
		if current != nil && !terminal {
			return nil, apperror.New(apperror.CodeFailedPrecondition, "a current goal is already being tracked")
		}
		goal.Objective, goal.Status, goal.Progress = p.Objective, "active", ""
	} else {
		if current == nil || terminal {
			return nil, apperror.New(apperror.CodeFailedPrecondition, "a current unfinished goal is required")
		}
		if p.Objective != "" {
			goal.Objective = p.Objective
		}
		if p.Status != "" {
			goal.Status = p.Status
		}
	}
	if p.Progress != nil {
		goal.Progress = *p.Progress
	}
	goal.Version++
	change, err := tx.ExecContext(ctx, `INSERT INTO session_goals(thread_id,workspace_id,objective,status,progress,version)
		VALUES(?,?,?,?,?,?) ON CONFLICT(thread_id,workspace_id) DO UPDATE SET
		objective=excluded.objective,status=excluded.status,progress=excluded.progress,version=excluded.version
		WHERE session_goals.version=?`,
		threadID, call.WorkspaceID, goal.Objective, goal.Status, goal.Progress, goal.Version, *p.ExpectedVersion)
	if err != nil {
		return nil, err
	}
	count, err := change.RowsAffected()
	if err != nil {
		return nil, err
	}
	if count != 1 {
		return nil, apperror.New(apperror.CodeConflict, "session goal version changed; read it again")
	}
	result, err := encode(&goal)
	if err != nil {
		return nil, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO session_goal_operations(operation_key_digest,invocation_id,request_fingerprint,result_json)
		VALUES(?,?,?,?)`, key, call.InvocationID, fingerprint, string(result))
	if err != nil {
		return nil, err
	}
	return result, tx.Commit()
}
