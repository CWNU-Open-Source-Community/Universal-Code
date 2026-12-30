package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
)

// One immutable event per admitted handoff, another per definitive report. Using
// the existing indexed, unique event ID preserves earlier generations even when
// a lease is revoked and the occurrence's single round row is reused.
func scheduledHandoffPrefix(jobID string) string {
	return "scheduled-handoff-" + scheduledJobDigest(jobID) + "-"
}

func scheduledHandoffID(l domain.ScheduledJobLease) string {
	// Only use fields independently authenticated by requireScheduledJobLeaseTx.
	// A caller-supplied operation-key alias cannot buy a second admission.
	identity := fmt.Sprintf("%s\x00%d\x00%d\x00%d\x00%s\x00%s",
		ts(l.OccurrenceAt), l.RoundOrdinal, l.Attempt, l.Generation, l.OwnerID, l.FenceToken)
	return scheduledHandoffPrefix(l.JobID) + scheduledJobDigest(identity)
}

const scheduledExecutorAccountingSource = "scheduled_job_executor_accounting"

// The GLOB prefix is a fixed alphabet digest; SQLite range-scans the unique
// event_id index for this one job, then probes the same index for each report.
func requireScheduledModelSlotTx(ctx context.Context, tx *sql.Tx, job domain.ScheduledJob) error {
	if job.ModelCalls >= job.Spec.MaxModelCalls {
		return apperror.New(apperror.CodeFailedPrecondition, "scheduled job model-call budget is exhausted")
	}
	var pending int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM run_events h
		WHERE h.event_id GLOB ? AND h.type = ? AND h.subject_id = ? AND h.source = ?
		AND NOT EXISTS (SELECT 1 FROM run_events r WHERE r.event_id = 'report-' || h.event_id
			AND r.type = ? AND r.source = h.source AND r.subject_id = h.subject_id AND r.run_id = h.run_id)`,
		scheduledHandoffPrefix(job.ID)+"*", events.ScheduledJobExecutorHandoffEvent,
		job.ID, scheduledExecutorAccountingSource, events.ScheduledJobExecutorReportedEvent).Scan(&pending); err != nil {
		return err
	}
	if job.ModelCalls+pending >= job.Spec.MaxModelCalls {
		return apperror.New(apperror.CodeFailedPrecondition, "scheduled job model-call budget is exhausted or reserved")
	}
	return nil
}

func appendScheduledExecutorFactTx(ctx context.Context, tx *sql.Tx, runID, missionID, id, kind string,
	lease domain.ScheduledJobLease, modelCalled *bool, at time.Time,
) error {
	payload := map[string]any{"occurrence_at": lease.OccurrenceAt, "attempt": lease.Attempt,
		"round": lease.RoundOrdinal, "claim_generation": lease.Generation}
	if modelCalled != nil {
		payload["model_called"] = *modelCalled
	}
	e, err := events.New(runID, missionID, kind, scheduledExecutorAccountingSource, lease.JobID, payload)
	if err != nil {
		return err
	}
	e.EventID, e.CreatedAt = id, at.UTC()
	_, err = insertRunEventTx(ctx, tx, e)
	return err
}

// BeginScheduledJobExecutorHandoff admits one optional executor invocation under
// a live fence. It reserves capacity, not a claim that the provider was called.
// A repeated begin is not another grant to dispatch.
func (s *SQLiteStore) BeginScheduledJobExecutorHandoff(ctx context.Context, lease domain.ScheduledJobLease, now time.Time) error {
	if err := lease.Validate(); err != nil || now.IsZero() {
		return apperror.New(apperror.CodeInvalidArgument, "invalid scheduler handoff")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	record, _, err := requireScheduledJobLeaseTx(ctx, tx, lease, now)
	if err != nil {
		return err
	}
	job := record.Job
	if job.Spec.ExecutionMode == domain.ScheduledJobAutomatic {
		return apperror.New(apperror.CodeFailedPrecondition, "automatic execution uses its own receipt")
	}
	if err := requireCurrentScheduledJobAuthorization(ctx, tx, job, now); err != nil {
		return err
	}
	if err := requireScheduledModelSlotTx(ctx, tx, job); err != nil {
		return err
	}
	run, err := getRunControlRunTx(ctx, tx, job.OwnerRunID)
	if err != nil {
		return err
	}
	if err := appendScheduledExecutorFactTx(ctx, tx, run.ID, run.MissionID, scheduledHandoffID(lease),
		events.ScheduledJobExecutorHandoffEvent, lease, nil, now); err != nil {
		return normalizeScheduledJobWriteError(err)
	}
	return tx.Commit()
}

func scheduledExecutorReportTx(ctx context.Context, tx *sql.Tx, jobID, handoffID string) (bool, bool, error) {
	var called bool
	err := tx.QueryRowContext(ctx, `SELECT json_extract(payload_json, '$.model_called') FROM run_events
		WHERE event_id = ? AND type = ? AND subject_id = ? AND source = ?`,
		"report-"+handoffID, events.ScheduledJobExecutorReportedEvent, jobID, scheduledExecutorAccountingSource).Scan(&called)
	if errors.Is(err, sql.ErrNoRows) {
		return false, false, nil
	}
	return called, err == nil, err
}

// RecordScheduledJobExecutorReport only records what an admitted executor says
// happened. This receipt is not a lease: it cannot advance status, cursors,
// notifications, authorization, or a successor's ownership. The raw fence is
// required to derive the original handoff ID, even after a newer generation.
func (s *SQLiteStore) RecordScheduledJobExecutorReport(ctx context.Context, lease domain.ScheduledJobLease, called bool, now time.Time) error {
	if err := lease.Validate(); err != nil || now.IsZero() || scheduledJobDigest(lease.FenceToken) != lease.FenceTokenSHA256 {
		return apperror.New(apperror.CodeInvalidArgument, "invalid scheduler dispatch report")
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	id := scheduledHandoffID(lease)
	prepared, ok, err := getRunEventByEventID(ctx, tx, id)
	if err != nil {
		return err
	}
	if !ok || prepared.Type != events.ScheduledJobExecutorHandoffEvent || prepared.Source != scheduledExecutorAccountingSource ||
		prepared.SubjectID != lease.JobID {
		return apperror.New(apperror.CodeConflict, "no matching scheduler dispatch was admitted")
	}
	prior, found, err := scheduledExecutorReportTx(ctx, tx, lease.JobID, id)
	if err != nil {
		return err
	}
	if found {
		if prior != called {
			return apperror.New(apperror.CodeConflict, "scheduler dispatch report conflicts with its receipt")
		}
		return nil
	}
	if err := appendScheduledExecutorFactTx(ctx, tx, prepared.RunID, prepared.MissionID, "report-"+id,
		events.ScheduledJobExecutorReportedEvent, lease, &called, now); err != nil {
		return err
	}
	if called {
		// A historical accounting projection only. Never copy an old worker's
		// job snapshot into a record which may now be terminal or re-owned.
		if err := requireScheduledReceiptProjection(tx.ExecContext(ctx, `UPDATE scheduled_jobs SET model_calls = model_calls + 1,
			revision = revision + 1 WHERE id = ?`, lease.JobID)); err != nil {
			return err
		}
		if err := requireScheduledReceiptProjection(tx.ExecContext(ctx, `UPDATE scheduled_job_rounds SET model_called = 1
			WHERE job_id = ? AND occurrence_at = ?`, lease.JobID, ts(lease.OccurrenceAt))); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func requireScheduledReceiptProjection(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	rows, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if rows != 1 {
		return apperror.New(apperror.CodeConflict, "scheduler dispatch accounting projection is missing")
	}
	return nil
}

// A normal successful/failing settlement may follow the accounting write.
// Legacy direct settlements without an executor receipt keep their original
// semantics, but cannot consume a slot held for someone else's in-flight call.
func accountScheduledDispositionTx(ctx context.Context, tx *sql.Tx, job *domain.ScheduledJob, lease domain.ScheduledJobLease, called bool) error {
	// Keep the ordinary zero-model desktop path untouched.
	if job.Spec.MaxModelCalls == 0 && !called {
		return nil
	}
	id := scheduledHandoffID(lease)
	previous, reported, err := scheduledExecutorReportTx(ctx, tx, job.ID, id)
	if err != nil {
		return err
	}
	if reported {
		if previous != called {
			return apperror.New(apperror.CodeConflict, "scheduler disposition disagrees with its model receipt")
		}
		return nil
	}
	// Prepared but unresolved handoffs must publish their definitive fact
	// first, not implicitly double-charge or discard a still-reserved slot.
	_, reserved, err := getRunEventByEventID(ctx, tx, id)
	if err != nil {
		return err
	}
	if reserved {
		return apperror.New(apperror.CodeConflict, "scheduler dispatch report has not arrived")
	}
	if !called {
		return nil
	}
	if err := requireScheduledModelSlotTx(ctx, tx, *job); err != nil {
		return err
	}
	job.ModelCalls++
	return nil
}
