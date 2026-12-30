package application_test

import (
	"context"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
)

// Exercise the actual Reconcile -> Claim -> optional executor -> final write path.
// Only the model is a stub; the store and context deadline are real.
func TestScheduledExecutorReportAtHardCutoff(t *testing.T) {
	for _, tc := range []struct {
		name                              string
		reported, reconcileFirst, elapsed bool
	}{
		{"report-before-reconcile", true, false, true},
		{"reconcile-before-report", true, true, false},
		{"no-model-dispatched", false, true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			state, run := newScheduledJobApplicationFixture(t)
			defer state.Close()
			at := time.Now().UTC()
			clock := &scheduledStaticClock{now: at}
			recovery := application.NewScheduledJobService(state).WithClock(clock)
			executor := &scheduledExecutorStub{result: application.ScheduledJobExecutionResult{ModelCalled: tc.reported}}
			executor.onExecute = func(execCtx context.Context, req application.ScheduledJobExecutionRequest) error {
				<-execCtx.Done()
				if execCtx.Err() != context.DeadlineExceeded {
					t.Fatalf("executor ended without hard deadline: %v", execCtx.Err())
				}
				clock.Set(req.Lease.ExpiresAt)
				if tc.reconcileFirst {
					if _, err := recovery.RunDue(ctx, "recovery-worker", clock.Now()); err != nil {
						t.Fatal(err)
					}
				}
				return execCtx.Err()
			}
			service := application.NewScheduledJobService(state).WithClock(clock).WithRoundExecutor(executor)
			req := scheduledReadOnlyRequest(run.ID, at, "cutoff-executor-receipt")
			req.MaxModelCalls = 1
			wantStop := domain.ScheduledJobStopDeadline
			if tc.elapsed {
				req.MaxElapsedSeconds = 1
				wantStop = domain.ScheduledJobStopElapsedBudget
			} else {
				req.DeadlineAt = at.Add(time.Second)
			}
			created, err := service.Create(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			if handled, err := service.RunDue(ctx, "executor-worker", at); !handled || err == nil || executor.Count() != 1 {
				t.Fatalf("worker: handled=%t, err=%v, dispatches=%d", handled, err, executor.Count())
			}
			if _, err := recovery.RunDue(ctx, "recovery-worker", clock.Now()); err != nil {
				t.Fatal(err)
			}
			job, err := state.GetScheduledJob(ctx, created.Job.ID)
			if err != nil {
				t.Fatal(err)
			}
			rs, err := state.ListScheduledJobRounds(ctx, created.Job.ID, 10)
			if err != nil || len(rs) != 1 {
				t.Fatalf("round count=%d error=%v", len(rs), err)
			}
			wantCalls := 0
			if tc.reported {
				wantCalls = 1
			}
			if job.ModelCalls != wantCalls || rs[0].ModelCalled != tc.reported || job.Status != domain.ScheduledJobExhausted || job.StopReason != wantStop || rs[0].Status != domain.ScheduledJobRoundFailed || rs[0].CompletedAt == nil || job.LastEventSequence != 0 || job.LastObservationSHA256 != "" || job.ActiveLeaseGeneration != 0 || job.PendingOccurrenceAt != nil {
				t.Fatalf("calls=%d/%d round.model_called=%t/%t job=%s/%s round=%s completed=%v sequence=%d active=%d", job.ModelCalls, wantCalls, rs[0].ModelCalled, tc.reported, job.Status, job.StopReason, rs[0].Status, rs[0].CompletedAt, job.LastEventSequence, job.ActiveLeaseGeneration)
			}
		})
	}
}

func TestScheduledExecutorInconsistentFactsDoNotReleaseSlot(t *testing.T) {
	ctx := t.Context()
	state, run := newScheduledJobApplicationFixture(t)
	defer state.Close()
	at := time.Now().UTC()
	clock := &scheduledStaticClock{now: at}
	executor := &scheduledExecutorStub{result: application.ScheduledJobExecutionResult{ToolCalled: true}}
	service := application.NewScheduledJobService(state).WithClock(clock).WithRoundExecutor(executor)
	req := scheduledReadOnlyRequest(run.ID, at, "malformed-executor-facts")
	created, err := service.Create(ctx, req)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.RunDue(ctx, "first-worker", at); err == nil || executor.Count() != 1 {
		t.Fatalf("invalid report accepted: %v", err)
	}
	clock.Set(executor.Last().Lease.ExpiresAt)
	if _, err := service.RunDue(ctx, "next-worker", clock.Now()); err == nil || executor.Count() != 1 {
		t.Fatalf("unresolved capacity was retried: calls=%d err=%v", executor.Count(), err)
	}
	es, err := state.ListRunEvents(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, e := range es {
		if e.SubjectID == created.Job.ID && e.Type == events.ScheduledJobExecutorReportedEvent {
			t.Fatal("contradictory result emitted a definitive receipt")
		}
		if e.SubjectID == created.Job.ID && e.Type == events.ScheduledJobExecutorHandoffEvent {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("expected one unresolved handoff, got %d", count)
	}
}
