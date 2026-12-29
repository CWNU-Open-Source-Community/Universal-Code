package store_test

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

func TestScheduledExecutorReceiptSurvivesReplacementAndRestart(t *testing.T) {
	for _, tc := range []struct {
		name   string
		called bool
	}{{"spent", true}, {"released", false}} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), "scheduler-receipts.db")
			st, err := store.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if st != nil {
					_ = st.Close()
				}
			})
			run := createScheduledStoreRun(t, st)
			at := time.Now().UTC()
			request := scheduledStoreRequest(run.ID, at)
			service := application.NewScheduledJobService(st).WithClock(&storeScheduledClock{now: at})
			if _, err := service.Create(ctx, request); err != nil {
				t.Fatal(err)
			}
			_, old, ok, err := st.ClaimDueScheduledJob(ctx, "old-worker", at)
			if !ok || err != nil {
				t.Fatalf("first claim: %t %v", ok, err)
			}
			if err := st.BeginScheduledJobExecutorHandoff(ctx, old, at); err != nil {
				t.Fatal(err)
			}
			if err := st.BeginScheduledJobExecutorHandoff(ctx, old, at); err == nil {
				t.Fatal("duplicate dispatch admitted")
			}

			// Same occurrence, distinct fence, after a real SQLite reopen.
			if err := st.Close(); err != nil {
				t.Fatal(err)
			}
			st, err = store.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			now := old.ExpiresAt
			if n, err := st.ReconcileScheduledJobs(ctx, now, 8); n != 1 || err != nil {
				t.Fatalf("reconcile: %d %v", n, err)
			}
			_, successor, ok, err := st.ClaimDueScheduledJob(ctx, "successor", now)
			if !ok || err != nil || successor.Generation <= old.Generation {
				t.Fatalf("replacement: ok=%t generation=%d err=%v", ok, successor.Generation, err)
			}
			if err := st.BeginScheduledJobExecutorHandoff(ctx, successor, now); err == nil {
				t.Fatal("outstanding slot reused before old worker reported")
			}
			fail := domain.ScheduledJobRoundFailure{ErrorCode: "test_failure", Result: "failed", ModelCalled: true}
			if _, _, _, err := st.FailScheduledJobRound(ctx, successor, fail, now); err == nil {
				t.Fatal("direct settlement stole outstanding slot")
			}
			if _, _, _, err := st.FailScheduledJobRound(ctx, old, fail, now); err == nil {
				t.Fatal("stale failure overwrote successor")
			}
			for _, mutate := range []func(*domain.ScheduledJobLease){
				func(l *domain.ScheduledJobLease) { l.OwnerID = "other-worker" },
				func(l *domain.ScheduledJobLease) { l.Attempt++ },
				func(l *domain.ScheduledJobLease) {
					l.FenceToken = successor.FenceToken
					l.FenceTokenSHA256 = successor.FenceTokenSHA256
				},
			} {
				wrong := old
				mutate(&wrong)
				if err := st.RecordScheduledJobExecutorReport(ctx, wrong, true, now); err == nil {
					t.Fatal("unbound historical receipt accepted")
				}
			}
			for i := 0; i < 2; i++ {
				if err := st.RecordScheduledJobExecutorReport(ctx, old, tc.called, now); err != nil {
					t.Fatal(err)
				}
			}
			if err := st.RecordScheduledJobExecutorReport(ctx, old, !tc.called, now); err == nil {
				t.Fatal("conflicting replay accepted")
			}
			job, err := st.GetScheduledJob(ctx, old.JobID)
			if err != nil {
				t.Fatal(err)
			}
			rs, err := st.ListScheduledJobRounds(ctx, old.JobID, 4)
			if err != nil || len(rs) != 1 {
				t.Fatalf("round count=%d err=%v", len(rs), err)
			}
			calls := 0
			if tc.called {
				calls = 1
			}
			if job.ModelCalls != calls || job.ActiveLeaseGeneration != successor.Generation || rs[0].ClaimGeneration != successor.Generation || rs[0].Status != domain.ScheduledJobRoundClaimed || rs[0].ModelCalled != tc.called || job.LastEventSequence != 0 || job.LastResult != "" {
				t.Fatalf("obsolete worker changed state: calls=%d/%d generation=%d status=%s round_called=%t cursor=%d", job.ModelCalls, calls, job.ActiveLeaseGeneration, rs[0].Status, rs[0].ModelCalled, job.LastEventSequence)
			}
			es, err := st.ListRunEvents(ctx, run.ID)
			if err != nil {
				t.Fatal(err)
			}
			var handoffs, reports int
			for _, e := range es {
				switch e.Type {
				case events.ScheduledJobExecutorHandoffEvent:
					handoffs++
				case events.ScheduledJobExecutorReportedEvent:
					reports++
				default:
					continue
				}
				if strings.Contains(e.PayloadJSON, old.FenceToken) || strings.Contains(e.EventID, old.FenceToken) {
					t.Fatal("raw fence disclosed")
				}
			}
			if handoffs != 1 || reports != 1 {
				t.Fatalf("had %d handoffs, %d definitive reports", handoffs, reports)
			}
			if err := st.BeginScheduledJobExecutorHandoff(ctx, successor, now); (err != nil) != tc.called {
				t.Fatalf("incorrect available budget after report: spent=%t err=%v", tc.called, err)
			}
			if tc.called {
				// A legitimate new owner can still settle its own observation,
				// but cannot erase positive evidence from the old generation.
				fail.ModelCalled = false
				settled, round, _, err := st.FailScheduledJobRound(ctx, successor, fail, now)
				if err != nil || !round.ModelCalled || settled.StopReason != domain.ScheduledJobStopModelBudget {
					t.Fatalf("successor erased historical usage: %+v, %v", round, err)
				}
			} else {
				if err := st.RecordScheduledJobExecutorReport(ctx, successor, true, now); err != nil {
					t.Fatal(err)
				}
				next, round, _, err := st.FailScheduledJobRound(ctx, successor, fail, now)
				if err != nil || next.ModelCalls != 1 || !round.ModelCalled || next.StopReason != domain.ScheduledJobStopModelBudget {
					t.Fatalf("normal failure double charged or missed model budget: %+v %+v %v", next, round, err)
				}
			}
		})
	}
}

func TestScheduledExecutorDuplicateAdmissionWithSpareBudget(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(filepath.Join(t.TempDir(), "admission.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	run := createScheduledStoreRun(t, st)
	at := time.Now().UTC()
	req := scheduledStoreRequest(run.ID, at)
	req.MaxModelCalls = 3
	service := application.NewScheduledJobService(st).WithClock(&storeScheduledClock{now: at})
	if _, err := service.Create(ctx, req); err != nil {
		t.Fatal(err)
	}
	_, lease, ok, err := st.ClaimDueScheduledJob(ctx, "executor", at)
	if !ok || err != nil {
		t.Fatalf("claim=%t err=%v", ok, err)
	}
	if err = st.BeginScheduledJobExecutorHandoff(ctx, lease, at); err != nil {
		t.Fatal(err)
	}
	alias := lease
	alias.OperationKey = "not-another-dispatch"
	if err := st.BeginScheduledJobExecutorHandoff(ctx, alias, at); err == nil {
		t.Fatal("same fenced attempt admitted twice")
	}
	// Complete/Fail cannot impersonate a provider result for an unresolved
	// admission, and they cannot contradict a fact already recorded.
	failure := domain.ScheduledJobRoundFailure{ErrorCode: "unavailable", Result: "before settlement"}
	if _, _, _, err := st.FailScheduledJobRound(ctx, lease, failure, at); err == nil {
		t.Fatal("unresolved handoff lost its disposition")
	}
	if err := st.RecordScheduledJobExecutorReport(ctx, lease, true, at); err != nil {
		t.Fatal(err)
	}
	if err := st.BeginScheduledJobExecutorHandoff(ctx, lease, at); err == nil {
		t.Fatal("settled attempt admitted twice")
	}
	if _, _, _, err := st.FailScheduledJobRound(ctx, lease, failure, at); err == nil {
		t.Fatal("normal settlement contradicted confirmed report")
	}
	failure.ModelCalled = true
	job, round, _, err := st.FailScheduledJobRound(ctx, lease, failure, at)
	if err != nil || job.ModelCalls != 1 || !round.ModelCalled || job.NextWakeAt == nil {
		t.Fatalf("calls=%d round=%t next=%v err=%v", job.ModelCalls, round.ModelCalled, job.NextWakeAt, err)
	}
	// Two positive facts from different attempts of the same occurrence
	// use two slots, even though the round aggregate was already true.
	retryAt := *job.NextWakeAt
	_, next, ok, err := st.ClaimDueScheduledJob(ctx, "next-executor", retryAt)
	if !ok || err != nil || next.Generation == lease.Generation {
		t.Fatalf("next claim: %t %v", ok, err)
	}
	if err := st.BeginScheduledJobExecutorHandoff(ctx, next, retryAt); err != nil {
		t.Fatal(err)
	}
	for _, used := range []domain.ScheduledJobLease{next, lease, next} {
		if err := st.RecordScheduledJobExecutorReport(ctx, used, true, retryAt); err != nil {
			t.Fatal(err)
		}
	}
	job, round, _, err = st.FailScheduledJobRound(ctx, next, failure, retryAt)
	if err != nil || job.ModelCalls != 2 || !round.ModelCalled {
		t.Fatalf("distinct attempts: calls=%d round=%t err=%v", job.ModelCalls, round.ModelCalled, err)
	}
}
