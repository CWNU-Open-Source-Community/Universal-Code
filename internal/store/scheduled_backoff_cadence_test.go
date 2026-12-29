package store_test

import (
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runmutation"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
	"path/filepath"
	"testing"
	"time"
)

func TestUnchangedPeriodicBackoffPreservesOccurrenceIdentity(t *testing.T) {
	const minute = time.Minute
	anchor := time.Date(2026, 9, 29, 12, 0, 0, 123456789, time.UTC)
	path := filepath.Join(t.TempDir(), "cadence.db")
	st, err := store.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = st.Close() }()
	run := createScheduledStoreRun(t, st)
	ctx := t.Context()
	req := scheduledStoreRequest(run.ID, anchor)
	req.MaxRounds = 6
	req.DeadlineAt = anchor.Add(24 * time.Hour)
	req.MaxElapsedSeconds = 86400
	created, err := application.NewScheduledJobService(st).WithClock(&storeScheduledClock{now: anchor}).Create(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	for i, row := range []struct {
		claim, finish, want time.Duration
		changed             bool
	}{
		{0, 1500 * time.Millisecond, minute, false},                               // ordinary execution latency is not a new anchor
		{minute, minute + time.Second, 3 * minute, false},                         // exponential 2-slot spacing, still aligned
		{3*minute + 20*time.Second, 3*minute + 21*time.Second, 7 * minute, false}, // late polling
		{7 * minute, 7*minute + time.Second, 8 * minute, true},                    // changed observation resets backoff
	} {
		job, lease, ok, err := st.ClaimDueScheduledJob(ctx, "cadence-worker", anchor.Add(row.claim))
		if err != nil || !ok {
			t.Fatalf("step %d: claim=%v err=%v", i, ok, err)
		}
		if job.ID != created.Job.ID || !lease.OccurrenceAt.Equal(*job.PendingOccurrenceAt) {
			t.Fatalf("step %d: wrong durable occurrence: %#v", i, lease)
		}
		job, _, _, err = st.CompleteScheduledJobRound(ctx, lease, domain.ScheduledJobRoundOutcome{EventSequence: int64(i + 1), ObservationSHA256: runmutation.Fingerprint("cadence", job.ID), TargetStatus: run.Status, Changed: row.changed, Result: "observed"}, anchor.Add(row.finish))
		if err != nil {
			t.Fatal(err)
		}
		want := anchor.Add(row.want)
		if job.NextWakeAt == nil || !job.NextWakeAt.Equal(want) {
			t.Fatalf("step %d: next wake=%v; want anchored slot %v", i, job.NextWakeAt, want)
		}
		if err = st.Close(); err != nil {
			t.Fatal(err)
		}
		st, err = store.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		saved, err := st.GetScheduledJob(ctx, job.ID)
		if err != nil || saved.NextWakeAt == nil || !saved.NextWakeAt.Equal(want) {
			t.Fatalf("step %d after reopen: next=%v err=%v", i, saved.NextWakeAt, err)
		}
		if _, _, early, err := st.ClaimDueScheduledJob(ctx, "early-worker", want.Add(-time.Nanosecond)); err != nil || early {
			t.Fatalf("step %d early claim=%v err=%v", i, early, err)
		}
	}
}
