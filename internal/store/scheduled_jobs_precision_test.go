package store_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

// Create through the normal service so wake and expiry use the same timestamp
// representation as persisted jobs, including its variable number of digits.
func scheduledPrecisionSetup(t *testing.T, now time.Time) (*store.SQLiteStore, func(time.Time, string) string) {
	t.Helper()
	state, err := store.Open(filepath.Join(t.TempDir(), "jobs.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { state.Close() })
	run := createScheduledStoreRun(t, state)
	service := application.NewScheduledJobService(state).WithClock(&storeScheduledClock{now: now})
	return state, func(anchor time.Time, name string) string {
		t.Helper()
		request := scheduledStoreRequest(run.ID, anchor)
		request.OperationKey = "precision-test-" + name
		result, err := service.Create(t.Context(), request)
		if err != nil {
			t.Fatal(err)
		}
		return result.Job.ID
	}
}

func TestScheduledJobExactWake(t *testing.T) {
	whole := time.Date(2026, 3, 4, 0, 0, 3, 0, time.UTC)
	state, create := scheduledPrecisionSetup(t, whole)
	due := whole.Add(499*time.Microsecond + time.Nanosecond)
	id := create(due, "fraction")
	if _, _, ok, err := state.ClaimDueScheduledJob(t.Context(), "worker", due.Add(-time.Nanosecond)); err != nil || ok {
		t.Fatalf("one nanosecond before wake: acquired=%t err=%v", ok, err)
	}
	if _, lease, ok, err := state.ClaimDueScheduledJob(t.Context(), "worker", due); err != nil || !ok || lease.JobID != id {
		t.Fatalf("at wake: job=%s want=%s acquired=%t err=%v", lease.JobID, id, ok, err)
	}
}

func TestScheduledJobExactWakeOrder(t *testing.T) {
	whole := time.Date(2026, 3, 4, 0, 0, 3, 0, time.UTC)
	state, create := scheduledPrecisionSetup(t, whole.Add(-time.Second))
	// Sorted text would put .101Z before .1Z, then the whole second last.
	third := create(whole.Add(101*time.Millisecond), "third")
	second := create(whole.Add(100*time.Millisecond), "second")
	first := create(whole, "first")
	for i, id := range []string{first, second, third} {
		_, lease, ok, err := state.ClaimDueScheduledJob(t.Context(), "worker", whole.Add(time.Second))
		if err != nil || !ok || lease.JobID != id {
			t.Fatalf("claim %d: job=%s want=%s acquired=%t err=%v", i, lease.JobID, id, ok, err)
		}
	}
}

func TestScheduledJobExactExpiry(t *testing.T) {
	due := time.Date(2026, 3, 4, 0, 0, 3, 499001, time.UTC)
	state, create := scheduledPrecisionSetup(t, due)
	id := create(due, "leased")
	_, first, ok, err := state.ClaimDueScheduledJob(t.Context(), "first-worker", due)
	if err != nil || !ok || first.JobID != id {
		t.Fatalf("initial lease: acquired=%t err=%v", ok, err)
	}
	justBefore := first.ExpiresAt.Add(-time.Nanosecond)
	t.Run("live lease cannot hide another due job", func(t *testing.T) {
		other := create(justBefore, "other")
		_, lease, ok, err := state.ClaimDueScheduledJob(t.Context(), "second-worker", justBefore)
		if err != nil || !ok || lease.JobID != other {
			t.Fatalf("other due job: got=%s want=%s acquired=%t err=%v", lease.JobID, other, ok, err)
		}
	})
	t.Run("reconcile never releases a live lease", func(t *testing.T) {
		if n, err := state.ReconcileScheduledJobs(t.Context(), justBefore, 1); err != nil || n != 0 {
			t.Fatalf("one nanosecond before expiry: reconciled=%d err=%v", n, err)
		}
	})
	t.Run("at expiry the same occurrence is reclaimable", func(t *testing.T) {
		if n, err := state.ReconcileScheduledJobs(t.Context(), first.ExpiresAt, 1); err != nil || n != 1 {
			t.Fatalf("at expiry: reconciled=%d err=%v", n, err)
		}
		_, lease, ok, err := state.ClaimDueScheduledJob(t.Context(), "recovery-worker", first.ExpiresAt)
		if err != nil || !ok || lease.JobID != id || lease.Generation <= first.Generation ||
			!lease.OccurrenceAt.Equal(first.OccurrenceAt) || lease.OperationKey != first.OperationKey {
			t.Fatalf("recovered lease: job=%s generation=%d acquired=%t err=%v", lease.JobID, lease.Generation, ok, err)
		}
	})
}

func TestScheduledJobExactExpiryOrder(t *testing.T) {
	whole := time.Date(2026, 3, 4, 0, 0, 3, 0, time.UTC)
	state, create := scheduledPrecisionSetup(t, whole)
	var jobs []string
	for _, item := range []struct {
		offset time.Duration
		key    string
	}{{0, "first"}, {time.Nanosecond, "second"}} {
		at := whole.Add(item.offset)
		id := create(at, item.key)
		if _, lease, ok, err := state.ClaimDueScheduledJob(t.Context(), "worker", at); err != nil || !ok || lease.JobID != id {
			t.Fatalf("initial claim for %s: acquired=%t err=%v", id, ok, err)
		}
		jobs = append(jobs, id)
	}
	afterBoth := whole.Add(domain.ScheduledJobLeaseSeconds*time.Second + time.Millisecond)
	if n, err := state.ReconcileScheduledJobs(t.Context(), afterBoth, 1); err != nil || n != 1 {
		t.Fatalf("limited reconcile: count=%d err=%v", n, err)
	}
	for i, id := range jobs {
		job, err := state.GetScheduledJob(t.Context(), id)
		if err != nil || (job.ActiveLeaseGeneration == 0) != (i == 0) {
			t.Fatalf("job %s generation=%d err=%v; earliest expiry should be released", id, job.ActiveLeaseGeneration, err)
		}
	}
}

func TestScheduledJobScopesSkipEarlierLiveAndUnconsented(t *testing.T) {
	whole := time.Date(2026, 3, 4, 0, 0, 3, 0, time.UTC)
	st, err := store.Open(filepath.Join(t.TempDir(), "scope.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	run := createScheduledStoreRun(t, st)
	service := application.NewScheduledJobService(st).WithClock(&storeScheduledClock{now: whole})
	makeJob := func(wake time.Time, key string, consent bool) string {
		r := scheduledStoreRequest(run.ID, wake)
		r.OperationKey = "precision-scope-" + key
		r.MaxModelCalls = 0
		if consent {
			r.ObservationConsentVersion = domain.ScheduledJobObservationConsentVersion
		}
		res, err := service.Create(t.Context(), r)
		if err != nil {
			t.Fatal(err)
		}
		return res.Job.ID
	}
	leased := makeJob(whole, "live", true)
	_, l, ok, err := st.ClaimDueObservationScheduledJob(t.Context(), "first", whole)
	if err != nil || !ok || l.JobID != leased {
		t.Fatalf("initial lease: %+v %v", l, err)
	}
	makeJob(whole, "unconfirmed", false)
	after := whole.Add(time.Second + time.Nanosecond)
	first := makeJob(after, "allowed-a", true)
	second := makeJob(after, "allowed-b", true)
	if second < first {
		first, second = second, first
	}
	for _, want := range []string{first, second} {
		_, l, ok, err := st.ClaimDueObservationScheduledJob(t.Context(), "second", after)
		if err != nil || !ok || l.JobID != want {
			t.Fatalf("wrong eligible tie winner: got %s want %s %v", l.JobID, want, err)
		}
	}
}
