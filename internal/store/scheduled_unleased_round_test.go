package store_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

// PendingOccurrenceAt, not a live worker, is the durable identity of the
// unfinished round. A stopped job must never advertise a retry that cannot run.
func TestScheduledJobTerminalStopSettlesUnleasedRound(t *testing.T) {
	for _, path := range []string{"cancel_backoff", "cancel_paused", "deadline_after_reconcile"} {
		t.Run(path, func(t *testing.T) {
			ctx := t.Context()
			at := time.Date(2026, 9, 29, 12, 0, 0, 0, time.UTC)
			dbPath := filepath.Join(t.TempDir(), "schedule.db")
			st, err := store.Open(dbPath)
			if err != nil {
				t.Fatal(err)
			}
			// Explicitly reopen for the history check; no process-local state may
			// be needed to diagnose a stopped schedule.
			defer st.Close()
			run := createScheduledStoreRun(t, st)
			clock := &storeScheduledClock{now: at}
			svc := application.NewScheduledJobService(st).WithClock(clock)
			created, err := svc.Create(ctx, scheduledStoreRequest(run.ID, at))
			if err != nil {
				t.Fatal(err)
			}
			job, lease, ok, err := st.ClaimDueScheduledJob(ctx, "first-worker", at)
			if err != nil || !ok || job.ID != created.Job.ID {
				t.Fatalf("initial claim ok=%t err=%v", ok, err)
			}
			control := func(action domain.ScheduledJobAction) {
				t.Helper()
				result, err := svc.Transition(ctx, application.TransitionScheduledJobRequest{
					Version: domain.ScheduledJobControlProtocolVersion, JobID: job.ID,
					RunID: run.ID, Action: action, RequestedBy: "operator",
					OperationKey: "settlement-" + string(action), ExpectedRevision: job.Revision,
				})
				if err != nil {
					t.Fatal(err)
				}
				job = result.Job
			}
			clock.now = at.Add(time.Millisecond)
			switch path {
			case "cancel_backoff":
				var retry domain.ScheduledJobRound
				job, retry, _, err = st.FailScheduledJobRound(ctx, lease, domain.ScheduledJobRoundFailure{
					ErrorCode: "unavailable", Result: "temporarily unavailable",
				}, clock.now)
				if err != nil || retry.Status != domain.ScheduledJobRoundRetryWait {
					t.Fatalf("retry=%+v err=%v", retry, err)
				}
				control(domain.ScheduledJobCancel)
			case "cancel_paused":
				control(domain.ScheduledJobPause)
				rounds, err := st.ListScheduledJobRounds(ctx, job.ID, 1)
				if err != nil || len(rounds) != 1 || rounds[0].Status != domain.ScheduledJobRoundRetryWait || rounds[0].CompletedAt != nil {
					t.Fatalf("pause must leave the original occurrence resumable: %+v %v", rounds, err)
				}
				control(domain.ScheduledJobCancel)
			case "deadline_after_reconcile":
				if n, err := st.ReconcileScheduledJobs(ctx, lease.ExpiresAt, 1); err != nil || n != 1 {
					t.Fatalf("reconcile: %d %v", n, err)
				}
				clock.now = job.Spec.DeadlineAt
				job, _, ok, err = st.ClaimDueScheduledJob(ctx, "next-worker", clock.now)
				if err != nil || ok || job.StopReason != domain.ScheduledJobStopDeadline {
					t.Fatalf("stop=%+v claimed=%t err=%v", job, ok, err)
				}
			}
			if !job.Status.Terminal() || job.PendingOccurrenceAt != nil || job.RoundsCompleted != 0 {
				t.Fatalf("inconsistent terminal projection: %+v", job)
			}
			if _, _, _, err := st.FailScheduledJobRound(ctx, lease, domain.ScheduledJobRoundFailure{
				ErrorCode: "unavailable", Result: "late write",
			}, clock.now); apperror.CodeOf(err) != apperror.CodeConflict {
				t.Fatalf("stale writer err=%v", err)
			}
			if err := st.Close(); err != nil {
				t.Fatal(err)
			}
			reopened, err := store.Open(dbPath)
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			rounds, err := reopened.ListScheduledJobRounds(ctx, job.ID, 2)
			if err != nil || len(rounds) != 1 {
				t.Fatalf("rounds=%d, err=%v", len(rounds), err)
			}
			r := rounds[0]
			if r.Status != domain.ScheduledJobRoundFailed || r.CompletedAt == nil || !r.CompletedAt.Equal(clock.now) ||
				r.ClaimGeneration != lease.Generation || r.Attempt != lease.Attempt || !r.OccurrenceAt.Equal(lease.OccurrenceAt) {
				t.Fatalf("terminal %s left status=%s completion=%v attempt=%d generation=%d", job.Status, r.Status, r.CompletedAt, r.Attempt, r.ClaimGeneration)
			}
			if path == "cancel_backoff" && (r.ErrorCode != "unavailable" || r.Result != "temporarily unavailable") {
				t.Fatalf("lost failure diagnosis: %+v", r)
			}
		})
	}
}
