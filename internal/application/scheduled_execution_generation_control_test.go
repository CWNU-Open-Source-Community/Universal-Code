package application_test

import (
	"context"
	"errors"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
	"sync"
	"testing"
	"time"
)

type generationProbeCall struct {
	ctx     context.Context
	release chan struct{}
}
type generationProbeStore struct {
	*store.SQLiteStore
	entered chan generationProbeCall
}

// Pause each execution just after the service registered cancellation, without
// holding a SQLite transaction. Claims, reconciliation and control are real.
func (s *generationProbeStore) GetScheduledJobExecutionConsent(ctx context.Context, _ string) (domain.ScheduledJobExecutionConsent, error) {
	call := generationProbeCall{ctx: ctx, release: make(chan struct{})}
	select {
	case s.entered <- call:
	case <-ctx.Done():
		return domain.ScheduledJobExecutionConsent{}, ctx.Err()
	}
	select {
	case <-call.release:
		return domain.ScheduledJobExecutionConsent{}, context.Canceled
	case <-ctx.Done():
		return domain.ScheduledJobExecutionConsent{}, ctx.Err()
	}
}

func TestAutomaticControlCancelsAllLocalClaimGenerations(t *testing.T) {
	for _, oldExits := range []bool{true, false} {
		action := domain.ScheduledJobCancel
		if oldExits {
			action = domain.ScheduledJobPause
		}
		t.Run(string(action), func(t *testing.T) {
			st, run, _ := scheduledAutomationFixture(t)
			ctx := t.Context()
			wrapped := &generationProbeStore{SQLiteStore: st, entered: make(chan generationProbeCall, 2)}
			now := time.Now().UTC().Add(time.Second)
			clock := &scheduledStaticClock{now: now}
			svc := application.NewScheduledJobService(wrapped).WithClock(clock).WithExecution(&scheduledAutomationTurns{runID: run.ID}, nil)
			req := scheduledAutomationRequest(run, now)
			req.Retry.MaxAttempts = 3
			created, err := svc.Create(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			parent, stop := context.WithCancel(ctx)
			var group sync.WaitGroup
			defer func() { stop(); group.Wait() }()
			begin := func(id string) (generationProbeCall, <-chan struct{}) {
				t.Helper()
				done := make(chan struct{})
				group.Add(1)
				go func() { defer group.Done(); defer close(done); _, _ = svc.RunDueConfirmed(parent, id, clock.Now()) }()
				select {
				case call := <-wrapped.entered:
					return call, done
				case <-done:
					t.Fatal("claimed generation did not reach execution")
				case <-time.After(4 * time.Second):
					t.Fatal("timed out before consent lookup")
				}
				panic("unreachable")
			}
			first, firstDone := begin("original-worker")
			initial, err := st.GetScheduledJob(ctx, created.Job.ID)
			if err != nil || initial.ActiveLeaseExpiresAt == nil {
				t.Fatalf("first lease: %#v err=%v", initial, err)
			}
			clock.Set(initial.ActiveLeaseExpiresAt.Add(time.Nanosecond))
			second, _ := begin("replacement-worker")
			replacement, err := st.GetScheduledJob(ctx, created.Job.ID)
			if err != nil || replacement.ActiveLeaseGeneration <= initial.ActiveLeaseGeneration {
				t.Fatalf("expected newer durable generation: %#v err=%v", replacement, err)
			}
			if oldExits {
				close(first.release)
				select {
				case <-firstDone:
				case <-time.After(4 * time.Second):
					t.Fatal("retired generation didn't exit")
				}
			}
			result, err := svc.Transition(ctx, application.TransitionScheduledJobRequest{Version: domain.ScheduledJobControlProtocolVersion, RunID: run.ID, JobID: created.Job.ID, Action: action, ExpectedRevision: replacement.Revision, OperationKey: "operator-stop-current", RequestedBy: "operator"})
			if err != nil || result.Job.ActiveLeaseGeneration != 0 {
				t.Fatalf("operator action failed: %#v err=%v", result.Job, err)
			}
			if !errors.Is(second.ctx.Err(), context.Canceled) {
				t.Errorf("replacement's local context still live after %s", action)
			}
			if !oldExits && !errors.Is(first.ctx.Err(), context.Canceled) {
				t.Errorf("older local context still live after %s", action)
			}
		})
	}
}

type delayedScheduleBoundary struct {
	*generationProbeStore
	claimCommitted, claimReleased chan struct{}
	pauseCommitted, pauseReleased chan struct{}
}

func (s *delayedScheduleBoundary) ClaimDueConfirmedScheduledJob(ctx context.Context, owner string, now time.Time) (domain.ScheduledJob, domain.ScheduledJobLease, bool, error) {
	job, lease, ok, err := s.SQLiteStore.ClaimDueConfirmedScheduledJob(ctx, owner, now)
	if err == nil && ok && s.claimCommitted != nil {
		close(s.claimCommitted)
		select {
		case <-s.claimReleased:
		case <-ctx.Done():
			return job, lease, false, ctx.Err()
		}
	}
	return job, lease, ok, err
}
func (s *delayedScheduleBoundary) TransitionScheduledJob(ctx context.Context, id string, action domain.ScheduledJobAction, rev int64, at time.Time, op domain.ScheduledJobOperation) (domain.ScheduledJob, bool, error) {
	job, replay, err := s.SQLiteStore.TransitionScheduledJob(ctx, id, action, rev, at, op)
	if err == nil && action == domain.ScheduledJobPause && s.pauseCommitted != nil {
		close(s.pauseCommitted)
		select {
		case <-s.pauseReleased:
		case <-ctx.Done():
			return job, replay, ctx.Err()
		}
	}
	return job, replay, err
}

func TestAutomaticControlAcrossDelayedStoreReturn(t *testing.T) {
	for _, race := range []string{"claim_returns_after_pause", "pause_returns_after_resume"} {
		t.Run(race, func(t *testing.T) {
			st, run, _ := scheduledAutomationFixture(t)
			ctx, stop := context.WithCancel(t.Context())
			var group sync.WaitGroup
			defer func() { stop(); group.Wait() }()
			now := time.Now().UTC().Add(time.Second)
			clock := &scheduledStaticClock{now: now}
			w := &delayedScheduleBoundary{generationProbeStore: &generationProbeStore{SQLiteStore: st, entered: make(chan generationProbeCall, 2)}}
			if race == "claim_returns_after_pause" {
				w.claimCommitted = make(chan struct{})
				w.claimReleased = make(chan struct{})
			} else {
				w.pauseCommitted = make(chan struct{})
				w.pauseReleased = make(chan struct{})
			}
			svc := application.NewScheduledJobService(w).WithClock(clock).WithExecution(&scheduledAutomationTurns{runID: run.ID}, nil)
			req := scheduledAutomationRequest(run, now)
			req.Retry.MaxAttempts = 3
			created, err := svc.Create(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			tick := func(owner string) <-chan struct{} {
				done := make(chan struct{})
				group.Add(1)
				go func() { defer group.Done(); defer close(done); _, _ = svc.RunDueConfirmed(ctx, owner, clock.Now()) }()
				return done
			}
			transition := func(action domain.ScheduledJobAction) error {
				job, err := st.GetScheduledJob(ctx, created.Job.ID)
				if err != nil {
					return err
				}
				_, err = svc.Transition(ctx, application.TransitionScheduledJobRequest{Version: domain.ScheduledJobControlProtocolVersion, RunID: run.ID, JobID: created.Job.ID, Action: action, ExpectedRevision: job.Revision, OperationKey: "operator-boundary-integration-" + string(action), RequestedBy: "operator"})
				return err
			}
			wait := func(c <-chan struct{}) {
				t.Helper()
				select {
				case <-c:
				case <-time.After(4 * time.Second):
					t.Fatal("did not reach expected operation boundary")
				}
			}
			awaitCall := func() generationProbeCall {
				t.Helper()
				select {
				case c := <-w.entered:
					return c
				case <-time.After(4 * time.Second):
					t.Fatal("missing execution callback")
					return generationProbeCall{}
				}
			}
			first := tick("initial-owner")
			if w.claimCommitted != nil {
				wait(w.claimCommitted)
				if err = transition(domain.ScheduledJobPause); err != nil {
					t.Fatal(err)
				}
				close(w.claimReleased)
				select {
				case <-first:
				case <-w.entered:
					t.Fatal("a claim returned after pause entered the executor")
				case <-time.After(4 * time.Second):
					t.Fatal("late claim did not stop")
				}
				return
			}
			older := awaitCall()
			control := make(chan error, 1)
			group.Add(1)
			go func() { defer group.Done(); control <- transition(domain.ScheduledJobPause) }()
			wait(w.pauseCommitted)
			if err = transition(domain.ScheduledJobResume); err != nil {
				t.Fatal(err)
			}
			_ = tick("resumed-owner")
			newer := awaitCall()
			close(w.pauseReleased)
			if err = <-control; err != nil {
				t.Fatal(err)
			}
			if !errors.Is(older.ctx.Err(), context.Canceled) {
				t.Error("pause failed to cancel pre-transition worker")
			}
			if newer.ctx.Err() != nil {
				t.Fatalf("stale pause cancelled resumed generation: %v", newer.ctx.Err())
			}
		})
	}
}
