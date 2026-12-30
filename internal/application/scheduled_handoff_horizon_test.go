package application_test

import (
	"context"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
)

func TestScheduledJobHandoffDeadlineUsesRemainingLease(t *testing.T) {
	ctx := t.Context()
	state, run := newScheduledJobApplicationFixture(t)
	defer state.Close()
	anchor := time.Now().UTC()
	clock := &scheduledStaticClock{now: anchor}
	executor := &scheduledExecutorStub{}
	const remaining = 2 * time.Second
	executor.onExecute = func(ctx context.Context, req application.ScheduledJobExecutionRequest) error {
		d, ok := ctx.Deadline()
		if !ok || time.Until(d) > remaining {
			t.Errorf("executor got %s; remaining job time is only %s", time.Until(d), remaining)
		}
		if !req.Lease.ExpiresAt.Equal(anchor.Add(remaining)) {
			t.Errorf("handoff exposed lease ending %s", req.Lease.ExpiresAt)
		}
		return nil
	}
	service := application.NewScheduledJobService(state).WithClock(clock).WithRoundExecutor(executor)
	request := scheduledReadOnlyRequest(run.ID, anchor, "scheduled-handoff-hard-cutoff")
	request.MaxElapsedSeconds = int64(remaining / time.Second)
	if _, err := service.Create(ctx, request); err != nil {
		t.Fatal(err)
	}
	handled, err := service.RunDue(ctx, "lease-worker", anchor)
	if err != nil || !handled || executor.Count() != 1 {
		t.Fatalf("handled=%t calls=%d err=%v", handled, executor.Count(), err)
	}
}
