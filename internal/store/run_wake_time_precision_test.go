package store

import (
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

func TestRunWakeDueExactBoundaries(t *testing.T) {
	ctx := t.Context()
	st := openWorkItemTestStore(t)
	run := createEligibleRunWakeTestRun(t, ctx, st)
	start := time.Date(2026, 9, 29, 12, 0, 0, 499001, time.UTC)
	intent, op := newRunWakeTestSchedule(run, start, 3)
	if _, _, _, err := st.CreateRunWakeIntent(ctx, intent, op); err != nil {
		t.Fatal(err)
	}
	check := func(at time.Time, want bool) {
		t.Helper()
		v, err := st.ListDueRunWakeIntents(ctx, at, 1, 1)
		if err != nil || len(v) > 1 || (len(v) == 1) != want || (want && v[0].ID != intent.ID) {
			t.Errorf("at %s got %d due, want due=%t err=%v", at, len(v), want, err)
		}
	}
	check(intent.NextWakeAt.Add(-time.Nanosecond), false)
	check(intent.NextWakeAt, true)
	_, l, ok, err := st.AcquireRunWake(ctx, intent.ID, "old-owner", "old-wake-lease", intent.NextWakeAt)
	if err != nil || !ok {
		t.Fatalf("claim: %t %v", ok, err)
	}
	check(l.ExpiresAt.Add(-time.Nanosecond), false)
	check(l.ExpiresAt, true)
	if _, err := application.NewRunService(st).Pause(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	check(intent.DeadlineAt.Add(-time.Nanosecond), false)
	check(intent.DeadlineAt, true)
}

func TestRunWakeDueExactOrderingBeforeLimit(t *testing.T) {
	ctx := t.Context()
	st := openWorkItemTestStore(t)
	base := time.Date(2026, 9, 29, 12, 0, 0, 0, time.UTC)
	var ordered [3]string
	// RFC3339Nano spells these as .101Z, .1Z and Z; sorting the text reverses
	// the expected winner of a one-item worker tick.
	for i, offset := range []time.Duration{101 * time.Millisecond, 100 * time.Millisecond, 0} {
		run := createEligibleRunWakeTestRun(t, ctx, st)
		intent, op := newRunWakeTestSchedule(run, base.Add(offset), 3)
		if _, _, _, err := st.CreateRunWakeIntent(ctx, intent, op); err != nil {
			t.Fatal(err)
		}
		ordered[2-i] = intent.ID
	}
	for i, want := range ordered {
		at := base.Add(2 * time.Second)
		due, err := st.ListDueRunWakeIntents(ctx, at, 1, 1)
		if err != nil || len(due) != 1 || due[0].ID != want {
			t.Fatalf("slot %d: due=%+v want=%s err=%v", i, due, want, err)
		}
		_, _, ok, err := st.AcquireRunWake(ctx, want, "worker", "lease-"+want, at)
		if err != nil || !ok {
			t.Fatalf("claim %d: ok=%t err=%v", i, ok, err)
		}
	}
}

func TestRunWakeExecutionLeaseBlocksThroughLastNanosecond(t *testing.T) {
	ctx := t.Context()
	st := openWorkItemTestStore(t)
	run := createEligibleRunWakeTestRun(t, ctx, st)
	intent, op := newRunWakeTestSchedule(run, time.Now().UTC(), 3)
	if _, _, _, err := st.CreateRunWakeIntent(ctx, intent, op); err != nil {
		t.Fatal(err)
	}
	l := acquireTestRunExecutionLease(t, ctx, st, run.ID)
	for _, at := range []time.Time{l.ExpiresAt.Add(-time.Nanosecond), l.ExpiresAt} {
		live := at.Before(l.ExpiresAt)
		due, err := st.ListDueRunWakeIntents(ctx, at, 1, 1)
		if err != nil || (len(due) == 0) != live {
			t.Errorf("live=%t candidates=%d err=%v", live, len(due), err)
		}
		v, _, ok, err := st.AcquireRunWake(ctx, intent.ID, "next-worker", "claimed-wake", at)
		if live {
			if err == nil || ok {
				t.Fatalf("admitted a wake while target Run execution lease still live: acquired=%t err=%v", ok, err)
			}
		} else if err != nil || !ok || v.Status != domain.RunWakeLeased {
			t.Fatalf("not admitted at exact expiry: acquired=%t status=%s err=%v", ok, v.Status, err)
		}
	}
}
