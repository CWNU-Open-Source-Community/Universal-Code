package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runmutation"
)

// AppliedThreadPermissionChange verifies the exact step from a pinned Run
// permission to a live operator selection. An independent Run or browser
// change is not a new binding for Standard Code, even if the modes match.
func (s *SQLiteStore) AppliedThreadPermissionChange(ctx context.Context, runID, before, after, beforeCDP, afterCDP string) (bool, error) {
	var threadSnapshotID, operation, runOperation, browserOperation string
	err := s.db.QueryRowContext(ctx, `SELECT a.thread_snapshot_id, op.operation_key_digest, ro.operation_key_digest, coalesce(bo.operation_key_digest,'')
		FROM thread_permission_applications a
		JOIN thread_execution_permission_operations op ON op.snapshot_id=a.thread_snapshot_id AND op.current_run_id=?
		JOIN threads t ON t.id=op.thread_id AND t.active_run_id=op.current_run_id AND t.status='active'
		JOIN run_execution_permission_snapshots p ON p.id=a.run_snapshot_id AND p.run_id=t.active_run_id
		JOIN run_execution_permission_snapshots prior ON prior.run_id=p.run_id AND prior.revision+1=p.revision
		JOIN run_execution_permission_operations ro ON ro.snapshot_id=p.id AND ro.run_id=p.run_id
		JOIN run_browser_cdp_permission_snapshots c ON c.id=a.previous_cdp_id AND c.run_id=p.run_id
		JOIN run_browser_cdp_permission_snapshots next ON next.id=? AND next.run_id=p.run_id
		    AND (next.id=c.id OR next.revision=c.revision+1)
		LEFT JOIN run_browser_cdp_permission_operations bo ON bo.snapshot_id=next.id AND bo.run_id=p.run_id
		WHERE prior.id=? AND p.id=? AND c.id=?
		  AND p.revision=(SELECT max(revision) FROM run_execution_permission_snapshots WHERE run_id=p.run_id)
		  AND next.revision=(SELECT max(revision) FROM run_browser_cdp_permission_snapshots WHERE run_id=p.run_id)`,
		runID, afterCDP, before, after, beforeCDP).Scan(&threadSnapshotID, &operation, &runOperation, &browserOperation)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return runOperation == runmutation.Fingerprint("thread_execution_permission_current_run_operation.v1", operation, runID, threadSnapshotID) &&
		(beforeCDP == afterCDP || browserOperation == runmutation.Fingerprint("thread_execution_permission_browser_cdp_operation.v1", operation, runID, threadSnapshotID)), nil
}

// ThreadPermissionRunEffect resolves a specific pair of current snapshots.
// A deferred operation keeps its original Run snapshot forever. After the
// boundary, only its application receipt can attest to the new binding.
// A separate Run selection matches neither, even if the modes match again.
func (s *SQLiteStore) ThreadPermissionRunEffect(ctx context.Context, threadSnapshotID, runSnapshotID string) (
	domain.ThreadExecutionPermissionCurrentRunEffect, error,
) {
	var effect domain.ThreadExecutionPermissionCurrentRunEffect
	err := s.db.QueryRowContext(ctx, `SELECT CASE WHEN a.run_snapshot_id=rp.id THEN 'applied'
			ELSE op.current_run_effect END
		FROM thread_execution_permission_operations op
		JOIN threads t ON t.id=op.thread_id AND t.active_run_id=op.current_run_id AND t.status='active'
		JOIN runs r ON r.id=t.active_run_id AND r.mission_id=t.mission_id
		JOIN thread_runs tr ON tr.thread_id=t.id AND tr.run_id=r.id
		JOIN thread_execution_permission_snapshots p ON p.id=op.snapshot_id
			AND p.thread_id=t.id AND p.protocol_version='thread_execution_permission.v2'
		JOIN run_execution_permission_snapshots rp ON rp.run_id=r.id
		LEFT JOIN thread_permission_applications a ON a.thread_snapshot_id=op.snapshot_id
		WHERE op.snapshot_id=? AND rp.id=?
			AND r.status IN ('created','preparing','running','waiting_approval','paused')
			AND (op.current_run_permission_snapshot_id=rp.id OR a.run_snapshot_id=rp.id)
			AND p.revision=(SELECT max(revision) FROM thread_execution_permission_snapshots WHERE thread_id=t.id)
			AND rp.revision=(SELECT max(revision) FROM run_execution_permission_snapshots WHERE run_id=r.id)`,
		threadSnapshotID, runSnapshotID).Scan(&effect)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return effect, err
}

// Only the original active Run and its unchanged starting snapshot may
// consume a deferred operation. A later Thread selection or independent Run
// change supersedes it, even when the mode subsequently cycles back.
const pendingThreadPermission = `SELECT op.operation_key_digest
	FROM thread_runs tr
	JOIN threads t ON t.id=tr.thread_id AND t.active_run_id=tr.run_id
	JOIN runs r ON r.id=tr.run_id AND r.mission_id=t.mission_id
	JOIN thread_execution_permission_snapshots p ON p.thread_id=t.id
		AND p.revision=(SELECT max(revision) FROM thread_execution_permission_snapshots WHERE thread_id=t.id)
	JOIN thread_execution_permission_operations op ON op.snapshot_id=p.id
		AND op.thread_id=t.id AND op.current_run_id=r.id AND op.current_run_effect='deferred'
	WHERE tr.run_id=? AND t.status='active' AND r.status='running'
		AND p.protocol_version='thread_execution_permission.v2'
		AND op.current_run_permission_snapshot_id=(
			SELECT id FROM run_execution_permission_snapshots WHERE run_id=r.id ORDER BY revision DESC LIMIT 1)`

// PendingThreadExecutionPermission is read-only. Most boundaries have no
// selection to apply and need neither a write transaction nor an authority.
func (s *SQLiteStore) PendingThreadExecutionPermission(ctx context.Context, runID string) (
	domain.ThreadExecutionPermissionSnapshot, bool, error,
) {
	snapshot, err := scanThreadExecutionPermissionSnapshot(s.db.QueryRowContext(ctx,
		threadExecutionPermissionSnapshotSelect+` WHERE id=(
			SELECT snapshot_id FROM thread_execution_permission_operations WHERE operation_key_digest=(`+
			pendingThreadPermission+`))`, runID))
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ThreadExecutionPermissionSnapshot{}, false, nil
	}
	return snapshot, err == nil, err
}

// ApplyPendingThreadExecutionPermission never creates process authority.
// The caller checks the live confirmation for the exact selection before
// and after this transaction. The SQL trigger independently checks the lease.
func (s *SQLiteStore) ApplyPendingThreadExecutionPermission(ctx context.Context,
	runID, expectedSnapshotID string, lease domain.RunExecutionLease,
) (domain.RunExecutionPermissionSnapshot, bool, error) {
	var zero domain.RunExecutionPermissionSnapshot
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return zero, false, err
	}
	defer tx.Rollback()
	if err := acquireRunExecutionPermissionWriteLockTx(ctx, tx, runID); err != nil {
		return zero, false, err
	}
	var digest string
	if err := tx.QueryRowContext(ctx, pendingThreadPermission, runID).Scan(&digest); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return zero, false, nil
		}
		return zero, false, err
	}
	selection, found, err := getThreadExecutionPermissionOperation(ctx, tx, digest)
	if err != nil || !found || selection.SnapshotID != expectedSnapshotID {
		return zero, false, err
	}
	preference, err := getThreadExecutionPermissionSnapshot(ctx, tx, selection.SnapshotID)
	if err != nil {
		return zero, false, err
	}
	if err := validateThreadExecutionPermissionOperationBinding(selection, preference); err != nil {
		return zero, false, err
	}
	thread, err := scanThread(tx.QueryRowContext(ctx, threadSelect+` WHERE id=?`, selection.ThreadID))
	if err != nil {
		return zero, false, err
	}
	result, err := applyThreadExecutionPermissionToCurrentRunTx(ctx, tx, thread, preference, selection, lease)
	if err != nil || !result.CurrentRunEffect.AppliesToCurrentRun() {
		return zero, false, err
	}
	next, err := getCurrentRunExecutionPermissionSnapshot(ctx, tx, runID)
	if err != nil {
		return zero, false, err
	}
	if err := tx.Commit(); err != nil {
		return zero, false, err
	}
	return next, true, nil
}

func threadPermissionBoundaryTx(ctx context.Context, tx *sql.Tx, runID string, lease domain.RunExecutionLease) (bool, error) {
	if lease != (domain.RunExecutionLease{}) {
		if lease.RunID != runID || lease.Validate() != nil || lease.Status != domain.RunExecutionLeaseActive {
			return false, apperror.New(apperror.CodeConflict, "Permission boundary requires this Run's execution lease")
		}
		current, found, err := getRunExecutionLeaseTx(ctx, tx, runID)
		if err != nil {
			return false, err
		}
		if !found || !sameRunExecutionLease(current, lease) || !current.ActiveAt(time.Now().UTC()) {
			return false, apperror.New(apperror.CodeConflict, "Permission boundary lease is stale, released or expired")
		}
	}
	var ready bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM thread_permission_boundaries
		WHERE run_id=? AND lease_id=? AND lease_generation=?)`, runID, lease.LeaseID, lease.Generation).Scan(&ready)
	return ready, err
}
