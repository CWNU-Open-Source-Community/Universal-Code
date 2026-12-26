package application_test

import (
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/idgen"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runmutation"
	"testing"
	"time"
)

func TestThreadExpiredOwnerRequiresExplicitContinuationAndReconcilesOnlyItsRequester(t *testing.T) {
	for _, tc := range []struct {
		name, actor, first string
		reconcile          bool
	}{
		{"interactive", "http_thread_operator", "http_thread_operator", true},
		{"noninteractive", "cli_exec_operator", "cli_exec_operator", false},
		{"mixed", "http_thread_operator", "cli_exec_operator", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			checkExpiredThreadOwnerReconciliation(t, tc.actor, tc.first, tc.reconcile)
		})
	}
}

func checkExpiredThreadOwnerReconciliation(t *testing.T, actor, first string, reconcile bool) {
	t.Helper()
	ctx := t.Context()
	provider := &lifecycleProvider{responses: []string{rootActionResponse(domain.RootActionFinish, "first", "complete", ""), rootActionResponse(domain.RootActionFinish, "second", "complete", "")}}
	st, turns, req := threadControlFixture(t, provider)
	req.RequestedBy = actor
	thread, err := st.GetThread(ctx, req.ThreadID)
	if err != nil {
		t.Fatal(err)
	}
	run, err := application.NewRunService(st).Start(ctx, thread.LastRunID)
	if err != nil {
		t.Fatal(err)
	}
	queued, err := application.NewThreadService(st).Submit(ctx, application.SubmitThreadMessageRequest{Version: req.Version, Content: req.Content, ThreadID: req.ThreadID, OperationKey: req.OperationKey, RequestedBy: first})
	if err != nil {
		t.Fatal(err)
	}
	old := func(key, actor string) domain.RunExecutionHandoffOperation {
		op := domain.RunExecutionHandoffOperation{ID: idgen.New("run-handoff"), ProtocolVersion: domain.RunExecutionHandoffProtocolVersion, RunID: run.ID, SessionID: run.SessionID, RequestedBy: actor, MaxSteps: 1, CreatedAt: time.Now().UTC(), KeyDigest: runmutation.RunExecutionHandoffOperationDigest(run.ID, key), RequestFingerprint: runmutation.RunExecutionHandoffRequestFingerprint(run.ID, actor, 1)}
		frozen, _, err := st.PrepareRunExecutionHandoff(ctx, op)
		if err != nil || len(frozen.Items) != 1 || frozen.Items[0].MessageID != queued.Message.ID {
			t.Fatalf("frozen=%+v err=%v", frozen, err)
		}
		return op
	}
	sibling := old("foreign-legacy-operation", "different_operator")
	original := old("abandoned-legacy-operation", req.RequestedBy)
	acquired, err := st.AcquireRunExecutionLease(ctx, domain.AcquireRunExecutionLeaseRequest{RunID: run.ID, OwnerID: "no-longer-alive", TTL: domain.MinRunExecutionLeaseTTL})
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Until(acquired.Lease.ExpiresAt) + 10*time.Millisecond)
	state, err := turns.ExecutionState(ctx, req.ThreadID)
	if err != nil || !state.LastTurnInterrupted || state.State != "idle" || provider.calls != 0 {
		t.Fatalf("unowned snapshot=%+v calls=%d err=%v", state, provider.calls, err)
	}
	// Merely reading the execution state may neither submit work nor retry any prior action.
	req.OperationKey, req.Content = "explicit-takeover-message", "continue the task"
	if _, err := turns.Execute(ctx, req); err != nil {
		t.Fatal(err)
	}
	stored, found, err := st.GetRunExecutionHandoff(ctx, original.KeyDigest)
	if err != nil || !found {
		t.Fatalf("original lookup: found=%t err=%v", found, err)
	}
	if reconcile && (stored.Result == nil || stored.Result.StopReason != "selection_reconciled" || stored.Result.StepsCompleted != 0 || stored.Result.CommittedCount != 1 || stored.Result.ModelCalled || stored.Result.ToolCalled) || !reconcile && stored.Result != nil {
		t.Fatalf("original receipt=%+v found=%v err=%v", stored.Result, found, err)
	}
	foreign, found, err := st.GetRunExecutionHandoff(ctx, sibling.KeyDigest)
	if err != nil || !found || foreign.Result != nil {
		t.Fatalf("foreign selection reconciled: %+v %v", foreign.Result, err)
	}
	if provider.calls != 2 {
		t.Fatalf("got %d model calls for two inputs", provider.calls)
	}
	if _, err := turns.Execute(ctx, req); err != nil || provider.calls != 2 {
		t.Fatalf("replayed=%d err=%v", provider.calls, err)
	}
}
