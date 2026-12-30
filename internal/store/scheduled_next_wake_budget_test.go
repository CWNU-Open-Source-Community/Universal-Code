package store_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runmutation"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

// Complete and skip both advance a periodic schedule. Neither may advertise
// an occurrence the same store would reject at admission.
func TestPeriodicAdvanceRespectsElapsedBudget(t *testing.T) {
	anchor := time.Date(2026, 9, 29, 12, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name              string
		elapsed, interval int64
		at                time.Duration
		skip, changed     bool
		deadline          time.Duration
		want              domain.ScheduledJobStopReason
	}{
		{"changed_equal", 60, 60, time.Second, false, true, time.Hour, domain.ScheduledJobStopElapsedBudget},
		{"unchanged_days_later", 30, 86400, time.Second, false, false, 72 * time.Hour, domain.ScheduledJobStopElapsedBudget},
		{"misfire_equal", 120, 60, 65 * time.Second, true, false, time.Hour, domain.ScheduledJobStopElapsedBudget},
		{"misfire_before_cutoff", 121, 60, 65 * time.Second, true, false, time.Hour, domain.ScheduledJobStopNone},
		{"changed_before_cutoff", 61, 60, time.Second, false, true, time.Hour, domain.ScheduledJobStopNone},
		{"explicit_deadline_wins_tie", 60, 60, time.Second, false, true, time.Minute, domain.ScheduledJobStopDeadline},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), "advance.db")
			st, err := store.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			run := createScheduledStoreRun(t, st)
			svc := application.NewScheduledJobService(st).WithClock(&storeScheduledClock{now: anchor})
			req := scheduledStoreRequest(run.ID, anchor)
			req.MaxElapsedSeconds = tc.elapsed
			req.Schedule.IntervalSeconds = tc.interval
			req.DeadlineAt = anchor.Add(tc.deadline)
			if tc.skip {
				req.Schedule.MisfirePolicy = domain.ScheduledJobMisfireSkip
			}
			created, err := svc.Create(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			now := anchor.Add(tc.at)
			claimAt := anchor
			if tc.skip {
				claimAt = now
			}
			job, lease, claimed, err := st.ClaimDueScheduledJob(ctx, "worker", claimAt)
			if err != nil || claimed == tc.skip {
				t.Fatalf("claim=%v err=%v", claimed, err)
			}
			if !tc.skip {
				job, _, _, err = st.CompleteScheduledJobRound(ctx, lease, domain.ScheduledJobRoundOutcome{EventSequence: 1, ObservationSHA256: runmutation.Fingerprint("advance_test", tc.name), TargetStatus: run.Status, Changed: tc.changed, Result: "observed target"}, now)
				if err != nil {
					t.Fatal(err)
				}
			}
			if job.StopReason != tc.want {
				t.Fatalf("round advanced: status=%s reason=%q next=%v; want reason=%q", job.Status, job.StopReason, job.NextWakeAt, tc.want)
			}
			if tc.want == domain.ScheduledJobStopNone {
				if job.Status != domain.ScheduledJobActive || job.NextWakeAt == nil || !job.NextWakeAt.Before(anchor.Add(time.Duration(tc.elapsed)*time.Second)) {
					t.Fatalf("lost admissible wake: %#v", job)
				}
			} else {
				if job.Status != domain.ScheduledJobExhausted || job.NextWakeAt != nil || job.CompletedAt == nil || !job.CompletedAt.Equal(now) {
					t.Fatalf("incomplete terminal projection: %#v", job)
				}
				_, _, claimed, err = st.ClaimDueScheduledJob(ctx, "later-worker", now.Add(72*time.Hour))
				if claimed || err != nil {
					t.Fatalf("claimed terminal occurrence: %v %v", claimed, err)
				}
			}
			if job.RoundsCompleted != 1 {
				t.Fatalf("rounds=%d, want 1", job.RoundsCompleted)
			}
			reopened, err := store.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer reopened.Close()
			saved, err := reopened.GetScheduledJob(ctx, created.Job.ID)
			if err != nil || saved.StopReason != job.StopReason || saved.Status != job.Status || (saved.NextWakeAt == nil) != (job.NextWakeAt == nil) {
				t.Fatalf("reopened projection: %#v err=%v", saved, err)
			}
		})
	}
}
