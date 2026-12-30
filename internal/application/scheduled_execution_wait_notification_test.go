package application_test

import (
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
	"testing"
	"time"
)

// Simulate an executor yielding one still-pending occurrence. No model or
// target worker is called; both claim fencing and durable receipts are real.
func TestAutomaticWaitNoticesFollowReasonTransitions(t *testing.T) {
	for _, mode := range []domain.ScheduledJobNotificationMode{domain.ScheduledJobNotifyChange, domain.ScheduledJobNotifyAll, domain.ScheduledJobNotifyFailure, domain.ScheduledJobNotifySilent} {
		t.Run(string(mode), func(t *testing.T) {
			st, run, path := scheduledAutomationFixture(t)
			ctx := t.Context()
			now := time.Now().UTC().Truncate(time.Millisecond)
			clock := &scheduledStaticClock{now: now}
			req := scheduledAutomationRequest(run, now)
			req.Notification = mode
			svc := application.NewScheduledJobService(st).WithClock(clock).WithExecution(&scheduledAutomationTurns{runID: run.ID}, nil)
			created, err := svc.Create(ctx, req)
			if err != nil {
				t.Fatal(err)
			}
			steps := []struct {
				state, summary string
				count          int
			}{{"blocked", "Workspace changed", 1}, {"blocked", "Workspace changed", 1}, {"waiting_approval", "Approval required", 2}, {"waiting_approval", "Approval required", 2}, {"blocked", "Workspace changed", 3}}
			for i, x := range steps {
				at := now.Add(time.Duration(i) * 6 * time.Second)
				_, lease, ok, err := st.ClaimDueConfirmedScheduledJob(ctx, "notice-worker", at)
				if err != nil || !ok {
					t.Fatalf("step %d claim=%v err=%v", i, ok, err)
				}
				e := domain.ScheduledJobExecution{JobID: created.Job.ID, OccurrenceAt: lease.OccurrenceAt, OperationKey: lease.OperationKey, State: x.state, Result: x.summary, CreatedAt: now, UpdatedAt: at}
				if _, err = st.SaveScheduledJobExecution(ctx, lease, e, at); err != nil {
					t.Fatal(err)
				}
				if err = st.YieldScheduledJobExecution(ctx, lease, x.summary, at); err != nil {
					t.Fatal(err)
				}
				if i == 1 {
					if err = st.Close(); err != nil {
						t.Fatal(err)
					}
					st, err = store.Open(path)
					if err != nil {
						t.Fatal(err)
					}
					defer st.Close()
				}
				got, err := st.ListScheduledJobNotifications(ctx, created.Job.ID, 10)
				if err != nil {
					t.Fatal(err)
				}
				want := x.count
				if mode == domain.ScheduledJobNotifyFailure || mode == domain.ScheduledJobNotifySilent {
					want = 0
				}
				if len(got) != want {
					t.Fatalf("step %d %s: got %d notifications %#v, want %d", i, x.state, len(got), got, want)
				}
				if want > 0 && (got[0].Kind != "change" || got[0].Summary != x.summary) {
					t.Fatalf("step %d: latest notice %#v", i, got[0])
				}
				job, err := st.GetScheduledJob(ctx, created.Job.ID)
				if err != nil || job.Status != domain.ScheduledJobActive || job.RoundsCompleted != 0 || job.PendingOccurrenceAt == nil {
					t.Fatalf("yield finished the occurrence: %#v err=%v", job, err)
				}
			}
		})
	}
}
