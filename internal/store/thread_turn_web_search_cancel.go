package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
)

// web_search runs synchronously. After the exact cancelled handoff releases
// its lease, no worker can still deliver a result for these calls. Record the
// interruption without retrying the request or assuming the provider never
// received it. Other pending tools still fence the entire transaction.
func settleCancelledWebSearchesTx(ctx context.Context, tx *sql.Tx, run domain.Run,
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

	// A batch may contain more searches after the interrupted one. They
	// have a request record but no execution start or completion event.
	rows, err := tx.QueryContext(ctx, `SELECT call.call_id, started.sequence IS NOT NULL
		FROM run_supervisor_tool_calls call
		JOIN run_events batch ON batch.run_id=call.run_id AND batch.type=? AND batch.source='run_supervisor'
		AND batch.subject_id=call.attempt_id||'/tool/'||call.round
		AND json_extract(batch.payload_json,'$.durable_call_ids['||(call.position-1)||']')=call.call_id
		LEFT JOIN run_events started ON started.run_id=call.run_id AND started.type=? AND started.subject_id=call.call_id
		WHERE call.run_id=? AND call.turn=? AND call.attempt_id=? AND call.status='pending' AND call.tool_name='web_search'
		AND batch.sequence>? AND batch.sequence<?
		AND (started.sequence IS NULL OR (started.source='run_supervisor' AND started.sequence>batch.sequence
			AND started.sequence<? AND json_extract(started.payload_json,'$.attempt_id')=call.attempt_id))
		ORDER BY call.round,call.position`, events.SupervisorToolBatchEvent, events.SupervisorToolExecutionStartedEvent,
		run.ID, cp.NextTurn, cp.AttemptID, handoff.Operation.EventSequence, result.CompletionEventSequence, result.CompletionEventSequence)
	if err != nil {
		return err
	}
	defer rows.Close()
	type pendingSearch struct {
		id      string
		started bool
	}
	var searches []pendingSearch
	for rows.Next() {
		var search pendingSearch
		if err := rows.Scan(&search.id, &search.started); err != nil {
			return err
		}
		searches = append(searches, search)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, search := range searches {
		call, err := getSupervisorToolCallTx(ctx, tx, cp, search.id)
		if err != nil {
			return err
		}
		message := "The turn stopped before this search was dispatched."
		if search.started {
			message = "The turn stopped before the search result was recorded. The provider may have received the request."
		}
		encoded, err := json.Marshal(map[string]any{
			"version": "supervisor_tool_result.v1", "tool": call.ToolName, "status": domain.SupervisorToolFailed,
			"code": apperror.CodeCancelled, "message": message,
			"metadata": map[string]string{"observed_failed_handoff": handoff.Operation.ID},
		})
		if err != nil {
			return err
		}
		// A later message may be closing a historical turn. The search
		// stopped with its original handoff, not when recovery ran.
		if _, err := recordSupervisorToolResultTx(ctx, tx, run, cp, call, domain.SupervisorToolResult{
			CallID: call.CallID, Status: domain.SupervisorToolFailed, ResultJSON: string(encoded),
			ErrorCode: string(apperror.CodeCancelled), CompletedAt: result.CompletedAt,
		}, search.started); err != nil {
			return err
		}
	}
	return nil
}
