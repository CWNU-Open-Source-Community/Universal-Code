package store

import (
	"context"
	"database/sql"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

// A handoff can contain messages from more than one ingress. Check the entire
// frozen selection in its transaction; never drop an item or change FIFO order.
func requireInteractiveHandoffItems(ctx context.Context, tx *sql.Tx, op domain.RunExecutionHandoffOperation, items []domain.RunExecutionHandoffItem) error {
	if !domain.IsInteractiveThreadOperator(op.RequestedBy) {
		return errNotInteractiveSelection
	}
	for _, item := range items {
		var actor string
		if err := tx.QueryRowContext(ctx, `SELECT requested_by FROM operator_steering_messages WHERE id=? AND run_id=? AND session_id=?`, item.MessageID, op.RunID, op.SessionID).Scan(&actor); err != nil {
			return err
		}
		if !domain.IsInteractiveThreadOperator(actor) {
			return errNotInteractiveSelection
		}
	}
	return nil
}

var errNotInteractiveSelection = apperror.New(apperror.CodeFailedPrecondition, "Mixed or noninteractive pending inputs require a separate explicit submission")

// ReconcileCoveredRunHandoffs closes only superseded selections under a fenced
// lease. The successor already completed every selected input in the same
// Run and Session for the same requester. No models or tools are executed.
func (s *SQLiteStore) ReconcileCoveredRunHandoffs(ctx context.Context, lease domain.RunExecutionLease, successorID string) error {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{})
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := requireRunExecutionLeaseTx(ctx, tx, lease.RunID, lease.LeaseID, lease.Generation); err != nil {
		return err
	}
	mode, err := getCurrentRunModeSnapshot(ctx, tx, lease.RunID)
	if err != nil {
		return err
	}
	if mode.Surface != domain.ExecutionSurfaceCode {
		return nil
	}
	successor, found, err := getRunExecutionHandoffByID(ctx, tx, successorID)
	if err != nil || !found {
		return err
	}
	if err := requireInteractiveHandoffItems(ctx, tx, successor.Operation, successor.Items); err != nil {
		if err == errNotInteractiveSelection {
			return nil
		}
		return err
	}
	result := successor.Result
	if result == nil || result.LeaseID != lease.LeaseID || result.LeaseGeneration != lease.Generation || successor.Operation.RunID != lease.RunID || len(successor.Items) == 0 ||
		result.Status != domain.RunExecutionHandoffCompleted || (result.StopReason != "turn_finish" && result.StopReason != "selection_drained" && result.StopReason != "root_finish") ||
		result.StepsCompleted != len(successor.Items) || result.CommittedCount != len(successor.Items) {
		return nil
	}
	if err := requireThreadToolEffectsSettledTx(ctx, tx, lease.RunID); err != nil {
		return err
	}
	rows, err := tx.QueryContext(ctx, `SELECT o.id FROM run_execution_handoff_operations o
 WHERE o.run_id=? AND o.session_id=? AND o.requested_by=? AND o.event_sequence<? AND o.selected_count>0
 AND NOT EXISTS(SELECT 1 FROM run_execution_handoff_results r WHERE r.operation_id=o.id)
 AND NOT EXISTS(SELECT 1 FROM run_execution_handoff_items item WHERE item.operation_id=o.id AND NOT EXISTS
 (SELECT 1 FROM run_execution_handoff_items confirmed WHERE confirmed.operation_id=? AND confirmed.message_id=item.message_id))
 ORDER BY o.event_sequence LIMIT 32`, lease.RunID, successor.Operation.SessionID, successor.Operation.RequestedBy, successor.Operation.EventSequence, successorID)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil || len(ids) == 0 {
		return err
	}
	run, err := getRunControlRunTx(ctx, tx, lease.RunID)
	if err != nil {
		return err
	}
	for _, id := range ids {
		old, found, err := getRunExecutionHandoffByID(ctx, tx, id)
		if err != nil {
			return err
		}
		if !found || old.Result != nil {
			continue
		}
		// The successor alone owns the steps, model calls and tools actually run.
		if _, err := completeRunExecutionHandoffTx(ctx, tx, old, run, domain.RunExecutionHandoffCompleted, "selection_reconciled", "", 0, false, false, lease, time.Now().UTC()); err != nil {
			return err
		}
	}
	return tx.Commit()
}
