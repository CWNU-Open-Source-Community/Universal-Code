package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

// web_search and native workspace reads run synchronously. The Supervisor
// joins parallel reads before releasing the cancelled handoff's lease, so no
// worker can still deliver a result. Other pending tools fence the transaction.
func settleCancelledReadsTx(ctx context.Context, tx *sql.Tx, run domain.Run,
	cp domain.SupervisorCheckpoint, handoff domain.RunExecutionHandoff,
) error {
	result := handoff.Result
	if result.StopReason != "cancelled" || !strings.EqualFold(result.ErrorCode, string(apperror.CodeCancelled)) ||
		result.LeaseID != cp.LeaseID || result.LeaseGeneration != cp.LeaseGeneration {
		return nil
	}
	lease, found, err := getRunExecutionLeaseTx(ctx, tx, run.ID)
	if err != nil {
		return err
	}
	if !found || lease.Status != domain.RunExecutionLeaseReleased || lease.LeaseID != cp.LeaseID ||
		lease.Generation != cp.LeaseGeneration || lease.ReleasedAt == nil || lease.ReleasedAt.Before(result.CompletedAt) {
		return nil
	}

	// A batch may contain queued reads after the interrupted one. They
	// have a request record but no execution start or completion event.
	rows, err := tx.QueryContext(ctx, `SELECT call.call_id, started.sequence IS NOT NULL
		FROM run_supervisor_tool_calls call
		JOIN run_events batch ON batch.run_id=call.run_id AND batch.type=? AND batch.source='run_supervisor'
		AND batch.subject_id=call.attempt_id||'/tool/'||call.round
		AND json_extract(batch.payload_json,'$.durable_call_ids['||(call.position-1)||']')=call.call_id
		LEFT JOIN run_events started ON started.run_id=call.run_id AND started.type=? AND started.subject_id=call.call_id
		WHERE call.run_id=? AND call.turn=? AND call.attempt_id=? AND call.status='pending'
		AND (call.tool_name=? OR (call.tool_name IN (?,?,?,?) AND ?
			AND NOT EXISTS (SELECT 1 FROM tool_approvals WHERE run_id=call.run_id AND status='pending')))
		AND batch.sequence>? AND batch.sequence<?
		AND (started.sequence IS NULL OR (started.source='run_supervisor' AND started.sequence>batch.sequence
			AND started.sequence<? AND json_extract(started.payload_json,'$.attempt_id')=call.attempt_id))
		ORDER BY call.round,call.position`, events.SupervisorToolBatchEvent, events.SupervisorToolExecutionStartedEvent,
		run.ID, cp.NextTurn, cp.AttemptID, toolgateway.WebSearchTool, toolgateway.WorkspaceListTool, toolgateway.WorkspaceReadTool,
		toolgateway.WorkspaceGlobTool, toolgateway.WorkspaceGrepTool, run.Status != domain.RunWaitingApproval,
		handoff.Operation.EventSequence, result.CompletionEventSequence, result.CompletionEventSequence)
	if err != nil {
		return err
	}
	defer rows.Close()
	type pendingRead struct {
		id      string
		started bool
	}
	var reads []pendingRead
	for rows.Next() {
		var read pendingRead
		if err := rows.Scan(&read.id, &read.started); err != nil {
			return err
		}
		reads = append(reads, read)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, read := range reads {
		call, err := getSupervisorToolCallTx(ctx, tx, cp, read.id)
		if err != nil {
			return err
		}
		message := "The turn stopped before this workspace read was dispatched."
		if call.ToolName == string(toolgateway.WebSearchTool) {
			message = "The turn stopped before this search was dispatched."
			if read.started {
				message = "The turn stopped before the search result was recorded. The provider may have received the request."
			}
		} else if read.started {
			message = "The turn stopped before the workspace read result was recorded."
		}
		encoded, err := json.Marshal(map[string]any{
			"version": "supervisor_tool_result.v1", "tool": call.ToolName, "status": domain.SupervisorToolFailed,
			"code": apperror.CodeCancelled, "message": message,
			"metadata": map[string]string{"observed_failed_handoff": handoff.Operation.ID},
		})
		if err != nil {
			return err
		}
		// A later message may be closing a historical turn. Preserve the
		// cancellation time of the original handoff.
		if _, err := recordSupervisorToolResultTx(ctx, tx, run, cp, call, domain.SupervisorToolResult{
			CallID: call.CallID, Status: domain.SupervisorToolFailed, ResultJSON: string(encoded),
			ErrorCode: string(apperror.CodeCancelled), CompletedAt: result.CompletedAt,
		}, read.started); err != nil {
			return err
		}
	}
	return nil
}
