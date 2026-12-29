package store_test

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

func TestScheduledJobLeasesRespectHardTimeHorizon(t *testing.T) {
	for _, bound := range []string{"deadline", "elapsed"} {
		for _, renew := range []bool{false, true} {
			name := bound + "/claim"
			if renew {
				name = bound + "/renew"
			}
			t.Run(name, func(t *testing.T) {
				ctx := t.Context()
				st, err := store.Open(filepath.Join(t.TempDir(), "horizon.db"))
				if err != nil {
					t.Fatal(err)
				}
				defer st.Close()
				run := createScheduledStoreRun(t, st)
				now := time.Date(2026, 9, 29, 12, 0, 0, 123456, time.UTC)
				svc := application.NewScheduledJobService(st).WithClock(&storeScheduledClock{now: now})
				r := scheduledStoreRequest(run.ID, now)
				// Claim tests place the bound inside the first lease. Renew tests
				// start with a full lease and cross the earlier bound on extension.
				ttl := time.Duration(domain.ScheduledJobLeaseSeconds) * time.Second
				span := 2 * time.Second
				if renew {
					span = ttl + time.Second
				}
				reason := domain.ScheduledJobStopDeadline
				if bound == "deadline" {
					r.DeadlineAt = now.Add(span)
				} else {
					r.MaxElapsedSeconds = int64(span / time.Second)
					reason = domain.ScheduledJobStopElapsedBudget
				}
				cutoff := now.Add(span)
				res, err := svc.Create(ctx, r)
				if err != nil {
					t.Fatal(err)
				}
				proj, lease, ok, err := st.ClaimDueScheduledJob(ctx, "lease-worker", now)
				if err != nil || !ok || proj.ID != res.Job.ID {
					t.Fatalf("claim: %t %v", ok, err)
				}
				if renew {
					if !lease.ExpiresAt.Equal(now.Add(ttl)) {
						t.Fatalf("first lease should remain full: %v", lease.ExpiresAt)
					}
					if ok, err := st.RenewScheduledJobLease(ctx, lease, now.Add(2*time.Second)); err != nil || !ok {
						t.Fatalf("renew: %t %v", ok, err)
					}
				} else if !lease.ExpiresAt.Equal(cutoff) {
					t.Errorf("returned expiry %v, want hard cutoff %v", lease.ExpiresAt, cutoff)
				}
				proj, err = st.GetScheduledJob(ctx, lease.JobID)
				if err != nil || proj.ActiveLeaseExpiresAt == nil || !proj.ActiveLeaseExpiresAt.Equal(cutoff) {
					t.Errorf("stored expiry %v, want %v; err=%v", proj.ActiveLeaseExpiresAt, cutoff, err)
				}
				const small = time.Nanosecond
				if n, err := st.ReconcileScheduledJobs(ctx, cutoff.Add(-small), 1); err != nil || n != 0 {
					t.Fatalf("early reconcile: n=%d err=%v", n, err)
				}
				if ok, err := st.RenewScheduledJobLease(ctx, lease, cutoff); ok || apperror.CodeOf(err) != apperror.CodeConflict {
					t.Errorf("old worker renewed at cutoff: %t %v", ok, err)
				}
				final, replacement, ok, err := st.ClaimDueScheduledJob(ctx, "replacement", cutoff)
				if err != nil || ok || replacement.JobID != "" || final.ID != proj.ID || final.StopReason != reason {
					t.Fatalf("hard stop: got job=%s stop_reason=%s replacement=%s ok=%t err=%v", final.ID, final.StopReason, replacement.JobID, ok, err)
				}
			})
		}
	}
	t.Run("reopened_legacy_lease", func(t *testing.T) {
		ctx := t.Context()
		path := filepath.Join(t.TempDir(), "legacy.db")
		st, err := store.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer st.Close()
		run := createScheduledStoreRun(t, st)
		now := time.Date(2026, 9, 29, 12, 0, 0, 123456, time.UTC)
		svc := application.NewScheduledJobService(st).WithClock(&storeScheduledClock{now: now})
		r := scheduledStoreRequest(run.ID, now)
		r.MaxElapsedSeconds = 2
		if _, err := svc.Create(ctx, r); err != nil {
			t.Fatal(err)
		}
		job, lease, ok, err := st.ClaimDueScheduledJob(ctx, "old-worker", now)
		if err != nil || !ok {
			t.Fatalf("claim ok=%t err=%v", ok, err)
		}
		if err := st.Close(); err != nil {
			t.Fatal(err)
		}
		// Older SQLite rows retain the full TTL. Reopen these bytes instead
		// of letting the new claim path silently normalize the fixture.
		raw, err := sql.Open("sqlite3", path)
		if err != nil {
			t.Fatal(err)
		}
		defer raw.Close()
		if _, err := raw.ExecContext(ctx, "UPDATE scheduled_jobs SET active_lease_expires_at=? WHERE id=?",
			now.Add(domain.ScheduledJobLeaseSeconds*time.Second).Format(time.RFC3339Nano), job.ID); err != nil {
			t.Fatal(err)
		}
		if err := raw.Close(); err != nil {
			t.Fatal(err)
		}
		reopened, err := store.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer reopened.Close()
		_, _, _, err = reopened.FailScheduledJobRound(ctx, lease, domain.ScheduledJobRoundFailure{
			ErrorCode: "unavailable", Result: "late legacy attempt",
		}, now.Add(2*time.Second))
		if apperror.CodeOf(err) != apperror.CodeConflict {
			t.Fatalf("reopened expired worker committed late result: %v", err)
		}
	})
}
