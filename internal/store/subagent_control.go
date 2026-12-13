package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/idgen"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runmutation"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

// All four operations use the exact pending call, its current root attempt and
// a direct child of the same Run. For sends this fence is inside the existing
// coordinator inbox transaction, including when replaying a lost receipt.
func requireSubagentControlScopeTx(ctx context.Context, tx *sql.Tx, call toolgateway.ToolCall) error {
	if call.Name != toolgateway.SubagentControlTool || call.RequestedBy != "run_supervisor" {
		return apperror.New(apperror.CodePolicyDenied, "subagent control belongs to the root Supervisor")
	}
	checkpoint := domain.SupervisorCheckpoint{RunID: call.RunID, NextTurn: call.SupervisorTurn, AttemptID: call.AgentAttemptID, LeaseID: call.LeaseID, LeaseGeneration: call.LeaseGeneration}
	run, _, err := requireActiveSupervisorAttemptTx(ctx, tx, checkpoint)
	if err != nil {
		return err
	}
	mode, err := getCurrentRunModeSnapshot(ctx, tx, run.ID)
	if err != nil {
		return err
	}
	if mode.Surface != domain.ExecutionSurfaceCode || run.SessionID != call.SessionID {
		return apperror.New(apperror.CodeConflict, "subagent control requires the current Code Session")
	}
	var valid bool
	err = tx.QueryRowContext(ctx, `SELECT EXISTS (
	 SELECT 1 FROM agent_nodes root JOIN threads t ON t.active_run_id=root.run_id
	 JOIN sessions sess ON sess.id=root.session_id
	 JOIN run_supervisor_tool_calls c ON c.run_id=root.run_id AND c.attempt_id=root.active_attempt_id
	 WHERE root.id=? AND root.run_id=? AND root.session_id=? AND root.role='root' AND root.status='running'
	 AND sess.status='active' AND sess.workspace_id=t.workspace_id AND t.workspace_id=? AND t.status='active' AND t.last_run_id=root.run_id
	 AND c.turn=? AND c.attempt_id=? AND c.call_id=? AND c.tool_name=? AND c.payload_json=? AND c.status='pending')`,
		call.AgentID, call.RunID, call.SessionID, call.WorkspaceID, call.SupervisorTurn, call.AgentAttemptID, call.SupervisorToolCallID, call.Name, string(call.Payload)).Scan(&valid)
	if err == nil && !valid {
		return apperror.New(apperror.CodeConflict, "subagent control caller no longer owns this Code turn and tool intent")
	}
	return err
}

const subagentStateSelect = `SELECT n.id, s.title, n.status, n.turns_used, n.turn_limit, n.tokens_used, n.token_limit, n.status_reason
 FROM agent_nodes n JOIN sessions s ON s.id=n.session_id
 WHERE n.run_id=? AND n.parent_id=? AND n.role='specialist'`

func scanSubagentState(row scanner) (toolgateway.SubagentState, error) {
	var state toolgateway.SubagentState
	err := row.Scan(&state.AgentID, &state.Title, &state.Status, &state.TurnsUsed, &state.TurnLimit, &state.TokensUsed, &state.TokenLimit, &state.StatusReason)
	return state, err
}

func (s *SQLiteStore) ExecuteSubagentControl(ctx context.Context, call toolgateway.ToolCall) (toolgateway.SubagentControlResult, error) {
	var result toolgateway.SubagentControlResult
	input, err := toolgateway.DecodeSubagentControl(call.Payload)
	if err != nil {
		return result, err
	}
	if input.Action == "send" {
		payload, err := json.Marshal(domain.AgentInstructionPayload{Version: domain.SpecialistInstructionOperationVersion, Operation: "append", Instruction: input.Instruction})
		if err != nil {
			return result, err
		}
		stored, replayed, err := s.sendAgentMessage(ctx, domain.AgentMessage{
			ID: idgen.New("agentmsg"), RunID: call.RunID, SenderAgentID: call.AgentID, RecipientAgentID: input.AgentID,
			Kind: domain.AgentMessageInstruction, Semantic: domain.AgentMessageSemanticMessage, PayloadJSON: string(payload),
		}, runmutation.Fingerprint("subagent_control.send", call.RunID, call.OperationKey), func(tx *sql.Tx) error {
			if err := requireSubagentControlScopeTx(ctx, tx, call); err != nil {
				return err
			}
			var owned bool
			if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM agent_nodes WHERE id=? AND run_id=? AND parent_id=? AND role='specialist')`,
				input.AgentID, call.RunID, call.AgentID).Scan(&owned); err != nil {
				return err
			}
			if !owned {
				return apperror.New(apperror.CodeNotFound, "no admitted direct child with this ID in the current Run")
			}
			return nil
		})
		if err != nil {
			return result, err
		}
		result.MessageID, result.Delivery, result.Replayed = stored.ID, stored.Status, replayed
		return result, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return result, err
	}
	defer tx.Rollback()
	if err := requireSubagentControlScopeTx(ctx, tx, call); err != nil {
		return result, err
	}
	if input.Action == "list" {
		const pageSize = 16
		rows, err := tx.QueryContext(ctx, subagentStateSelect+` ORDER BY n.created_at,n.id LIMIT ? OFFSET ?`, call.RunID, call.AgentID, pageSize+1, input.Offset)
		if err != nil {
			return result, err
		}
		defer rows.Close()
		for rows.Next() {
			child, err := scanSubagentState(rows)
			if err != nil {
				return result, err
			}
			if len(result.Agents) == pageSize {
				result.NextOffset = input.Offset + pageSize
				break
			}
			// The longer reason and optional completion report belong in status.
			child.StatusReason = ""
			result.Agents = append(result.Agents, child)
		}
		n := len(result.Agents)
		result.Count = &n
		return result, rows.Err()
	}
	state, err := scanSubagentState(tx.QueryRowContext(ctx, subagentStateSelect+` AND n.id=?`, call.RunID, call.AgentID, input.AgentID))
	if errors.Is(err, sql.ErrNoRows) {
		return result, apperror.New(apperror.CodeNotFound, "no admitted direct child with this ID in the current Run")
	}
	if err != nil {
		return result, err
	}
	result.Agent = &state
	if state.Status == domain.AgentCompleted {
		completion, err := scanAgentCompletion(tx.QueryRowContext(ctx, agentCompletionSelect+` WHERE completion.run_id=? AND completion.parent_agent_id=? AND completion.agent_id=?`, call.RunID, call.AgentID, state.AgentID))
		if err != nil {
			return result, err
		}
		result.Report = &completion.Report
	}
	result.Waiting = input.Action == "wait" && (state.Status == domain.AgentRunning ||
		state.Status == domain.AgentReady && state.TurnsUsed < state.TurnLimit && (state.TokenLimit == 0 || state.TokensUsed < state.TokenLimit))
	return result, nil
}
