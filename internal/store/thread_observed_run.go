package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/pricing"
)

// This guard is inside both transactions that can bind a follow-up to a Run:
// first before creating a successor, then before committing the actual message.
// It is deliberately *after* replay of an existing durable message.
func checkObservedThreadRunTx(ctx context.Context, tx *sql.Tx, thread domain.Thread, observed string) error {
	if observed == "" {
		return nil
	}
	run, err := getRunControlRunTx(ctx, tx, observed)
	if err != nil {
		return err
	}
	var bound string
	if err := tx.QueryRowContext(ctx, "SELECT thread_id FROM thread_runs WHERE run_id = ?", observed).Scan(&bound); err != nil {
		return err
	}
	deny := func() error {
		return apperror.Wrap(apperror.CodeFailedPrecondition, domain.ErrObservedThreadRunStopped.Error(), domain.ErrObservedThreadRunStopped)
	}
	if bound != thread.ID || run.MissionID != thread.MissionID || !thread.CanAcceptMessages() {
		return deny()
	}
	cp, found, err := getSupervisorCheckpointTx(ctx, tx, observed)
	if err != nil {
		return err
	}
	if found && threadCheckpointBudgetExhausted(run, cp) {
		return deny()
	}
	switch run.Status {
	case domain.RunCreated, domain.RunPreparing, domain.RunRunning, domain.RunWaitingApproval:
		// Approval waits allow queue admission on this exact Run (ADR 0132).
		// The Thread turn still stops before execution until approval.
		if thread.ActiveRunID == observed {
			return nil
		}
	case domain.RunCompleted:
		remaining, err := completedObservedRunHasBudgetTx(ctx, tx, run)
		if err != nil {
			return err
		}
		if !remaining {
			return deny()
		}
		if thread.ActiveRunID == "" && thread.LastRunID == observed {
			return nil
		}
		if thread.ActiveRunID != "" {
			var predecessor string
			if err := tx.QueryRowContext(ctx, "SELECT COALESCE(predecessor_run_id,'') FROM thread_runs WHERE thread_id=? AND run_id=?", thread.ID, thread.ActiveRunID).Scan(&predecessor); err != nil {
				return err
			}
			if predecessor == observed {
				active, err := getRunControlRunTx(ctx, tx, thread.ActiveRunID)
				if err != nil {
					return err
				}
				switch active.Status {
				case domain.RunCreated, domain.RunPreparing, domain.RunRunning, domain.RunWaitingApproval:
					return nil
				}
			}
		}
	}
	return deny()
}

// A fresh explicit turn can request another budget; a message typed in flight
// cannot use a new epoch to escape an exhausted old shared ledger. Read the
// ledger in the admission transaction without reconciling, reserving or paying.
func completedObservedRunHasBudgetTx(ctx context.Context, tx *sql.Tx, run domain.Run) (bool, error) {
	if run.Budget.MaxToolCalls > 0 {
		used, err := getRunToolCallCountTx(ctx, tx, run.ID)
		if err != nil || used >= run.Budget.MaxToolCalls {
			return false, err
		}
	}
	if run.Budget.MaxTokens > 0 || run.Budget.TimeoutSeconds > 0 {
		usage, err := getRunAgentUsageTx(ctx, tx, run.ID)
		if err != nil {
			return false, err
		}
		if (run.Budget.MaxTokens > 0 && usage.TotalTokens >= run.Budget.MaxTokens) ||
			(run.Budget.TimeoutSeconds > 0 && usage.TotalExecutionMillis >= run.Budget.TimeoutSeconds*1000) {
			return false, nil
		}
	}
	if run.Budget.MaxCostUSD > 0 {
		capMicros, err := pricing.USDToMicros(run.Budget.MaxCostUSD)
		if err != nil {
			return false, err
		}
		if capMicros <= 0 {
			return true, nil
		} // No effective Run cap.
		usage, err := getMonetaryUsageTx(ctx, tx, run.ID, capMicros)
		if errors.Is(err, sql.ErrNoRows) {
			// No ledger is normal for an unused budget, but a missing
			// aggregate with existing reservations is not proof of funds.
			var reserved bool
			if e := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM run_monetary_reservations WHERE run_id=?)", run.ID).Scan(&reserved); e != nil {
				return false, e
			}
			if reserved {
				return false, apperror.New(apperror.CodeFailedPrecondition, "monetary reservations are missing their aggregate")
			}
			return true, nil
		}
		if err != nil || usage.RemainingMicros <= 0 {
			return false, err
		}
	}
	return true, nil
}
