package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
)

// A crash or an older client can leave a prepared input behind after a failed
// handoff. Only its last, explicitly released owner can be settled. The normal
// archive checks still fence active agents, processes and unconfirmed effects.
func settleFailedThreadArchiveTx(ctx context.Context, tx *sql.Tx, threadID string, run domain.Run) error {
	var handoffID, released, completed string
	// A retry can acquire a new lease for the same attempt without reissuing
	// its tools. The original delivery, not the last lease, starts the attempt.
	var preparedSequence, endSequence int64
	err := tx.QueryRowContext(ctx, `SELECT op.id, prepared.sequence, result.completion_event_sequence,
			lease.released_at, result.completed_at
		FROM run_supervisor_checkpoints cp
		JOIN run_execution_leases lease ON lease.run_id=cp.run_id
			AND lease.lease_id=cp.lease_id AND lease.generation=cp.lease_generation
		JOIN run_execution_handoff_results result ON result.lease_id=lease.lease_id
			AND result.lease_generation=lease.generation
		JOIN run_execution_handoff_operations op ON op.id=result.operation_id AND op.run_id=cp.run_id
		JOIN run_execution_handoff_items item ON item.operation_id=result.operation_id
		JOIN operator_steering_deliveries delivery ON delivery.message_id=item.message_id
			AND delivery.run_id=cp.run_id AND delivery.attempt_id=cp.attempt_id AND delivery.turn=cp.next_turn
		JOIN run_events prepared ON prepared.run_id=cp.run_id AND prepared.type=? AND prepared.source='run_supervisor'
			AND prepared.subject_id=delivery.id AND prepared.sequence<result.completion_event_sequence
			AND json_extract(prepared.payload_json,'$.message_id')=delivery.message_id
			AND json_extract(prepared.payload_json,'$.attempt_id')=delivery.attempt_id
			AND json_extract(prepared.payload_json,'$.turn')=delivery.turn
		WHERE cp.run_id=? AND cp.phase IN ('turn_failed','turn_started') AND delivery.status='prepared'
			AND lease.status='released' AND result.status='failed'
			AND op.event_sequence=(SELECT MAX(event_sequence) FROM run_execution_handoff_operations WHERE run_id=cp.run_id)
			AND NOT EXISTS (SELECT 1 FROM agent_nodes a WHERE a.run_id=cp.run_id
				AND (a.status='running' OR a.active_attempt_id<>'')
				AND (COALESCE(a.parent_id,'')<>'' OR a.active_attempt_id<>cp.attempt_id))`, events.OperatorSteeringPreparedEvent, run.ID).
		Scan(&handoffID, &preparedSequence, &endSequence, &released, &completed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	// SQLite date functions round sub-millisecond timestamps.
	if finished := parseTS(completed); finished.IsZero() || parseTS(released).Before(finished) {
		return nil
	}
	cp, found, err := getSupervisorCheckpointTx(ctx, tx, run.ID)
	if err != nil {
		return err
	}
	if !found {
		return apperror.New(apperror.CodeConflict, "Thread archive checkpoint changed")
	}
	if err := cancelUndispatchedArchiveToolsTx(ctx, tx, run, cp, preparedSequence, endSequence); err != nil {
		return err
	}
	_, closed, err := endFailedThreadTurnTx(ctx, tx, threadID, run.ID, handoffID)
	if err != nil {
		return err
	}
	if !closed {
		return apperror.New(apperror.CodeConflict, "Thread archive input changed")
	}
	return nil
}

// Older tool batches can be left in the queue without execution-start events.
// Only store-local requests with no durable mutation can be cancelled here.
// Never infer that a command, file write or external request did not happen.
func cancelUndispatchedArchiveToolsTx(ctx context.Context, tx *sql.Tx, run domain.Run,
	cp domain.SupervisorCheckpoint, startSequence, endSequence int64,
) error {
	rows, err := tx.QueryContext(ctx, `SELECT call.call_id FROM run_supervisor_tool_calls call
		JOIN run_events batch ON batch.run_id=call.run_id AND batch.type=? AND batch.source='run_supervisor'
			AND batch.subject_id=call.attempt_id||'/tool/'||call.round
			AND batch.sequence>? AND batch.sequence<?
			AND json_extract(batch.payload_json,'$.turn')=call.turn
			AND json_extract(batch.payload_json,'$.round')=call.round
			AND json_extract(batch.payload_json,'$.attempt_id')=call.attempt_id
			AND json_extract(batch.payload_json,'$.tools['||(call.position-1)||']')=call.tool_name
			AND (json_type(batch.payload_json,'$.durable_call_ids') IS NULL OR
				json_extract(batch.payload_json,'$.durable_call_ids['||(call.position-1)||']')=call.call_id)
		WHERE call.run_id=? AND call.turn=? AND call.attempt_id=? AND call.status='pending'
			AND call.result_json='' AND call.error_code='' AND length(call.authority_json)=0
			AND NOT EXISTS (SELECT 1 FROM run_events e WHERE e.run_id=call.run_id AND e.subject_id=call.call_id
				AND e.type IN (?,?,?))
			AND ((call.tool_name IN ('work_item_create','note_create')
				AND NOT EXISTS (SELECT 1 FROM structured_tool_operations op WHERE op.run_id=call.run_id AND op.tool_name=call.tool_name)
				AND (call.tool_name<>'work_item_create' OR NOT EXISTS (SELECT 1 FROM work_items w WHERE w.run_id=call.run_id))
				AND (call.tool_name<>'note_create' OR NOT EXISTS (SELECT 1 FROM notes n WHERE n.run_id=call.run_id)))
			OR (call.tool_name='controlled_command_propose'
				AND NOT EXISTS (SELECT 1 FROM controlled_command_proposal_operations op WHERE op.run_id=call.run_id)
				AND NOT EXISTS (SELECT 1 FROM controlled_command_proposals p WHERE p.run_id=call.run_id)
				AND NOT EXISTS (SELECT 1 FROM controlled_command_execution_intents i WHERE i.run_id=call.run_id)))
		ORDER BY call.round,call.position`, events.SupervisorToolBatchEvent, startSequence, endSequence,
		run.ID, cp.NextTurn, cp.AttemptID,
		events.SupervisorToolExecutionStartedEvent, events.SupervisorToolExecutionCompletedEvent, events.SupervisorToolResultEvent)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, id := range ids {
		call, err := getSupervisorToolCallTx(ctx, tx, cp, id)
		if err != nil {
			return err
		}
		payload, err := json.Marshal(map[string]string{
			"version": "supervisor_tool_result.v1", "tool": call.ToolName, "status": "failed",
			"code": string(apperror.CodeCancelled), "outcome": "not_dispatched",
			"message": "The conversation was archived after a failed turn. No operation was recorded for this request.",
		})
		if err != nil {
			return err
		}
		if _, err := recordSupervisorToolResultTx(ctx, tx, run, cp, call, domain.SupervisorToolResult{
			CallID: id, Status: domain.SupervisorToolFailed, ErrorCode: string(apperror.CodeCancelled),
			ResultJSON: string(payload), CompletedAt: time.Now().UTC(),
		}, false); err != nil {
			return err
		}
	}
	return nil
}
