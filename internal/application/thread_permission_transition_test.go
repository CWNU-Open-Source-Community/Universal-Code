package application

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

func TestPendingThreadPermissionBindsOnlyTheCurrentLiveConfirmation(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(filepath.Join(t.TempDir(), "pending-grant.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	runs := NewRunService(st)
	_, run, err := runs.Create(ctx, CreateRunRequest{
		Goal: "apply only the current explicit user selection", Profile: "code", Budget: domain.Budget{MaxTurns: 3},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runs.Start(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	acquired, err := st.AcquireRunExecutionLease(ctx, domain.AcquireRunExecutionLeaseRequest{
		RunID: run.ID, OwnerID: "current-boundary-owner", TTL: time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	lease := acquired.Lease
	if _, err := st.BeginSupervisorTurn(ctx, lease, "continue with the current tools"); err != nil {
		t.Fatal(err)
	}
	authority := domain.NewExecutionPermissionRuntimeAuthority()
	caps := domain.ExecutionPermissionRuntimeCapabilities{
		OperatorApprovalEnabled: true, DangerFullAccessEnabled: true, RuntimeAuthority: authority,
	}
	service := NewThreadExecutionPermissionService(st, caps)
	request := ChangeThreadExecutionPermissionRequest{
		ThreadID: domain.InitialThreadID(run.ID), Mode: "full", ConfirmFull: true, RequestedBy: "test_operator",
		OperationKey: "live-selection-during-turn-0001", Reason: "explicit Full for the next operation",
	}
	pending, err := service.Change(ctx, request)
	if err != nil || pending.CurrentRunEffect != domain.ThreadExecutionPermissionDeferred {
		t.Fatalf("expected pending Full: %+v err=%v", pending, err)
	}
	fence, err := authority.IssueRunAuthorizationFence(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, cold := range []*domain.ExecutionPermissionRuntimeAuthority{nil, domain.NewExecutionPermissionRuntimeAuthority()} {
		if err := applyPendingThreadPermission(ctx, st, cold, run.ID, lease); err != nil {
			t.Fatal(err)
		}
		before, err := st.GetRunExecutionPermission(ctx, run.ID)
		if err != nil || before.Mode != domain.RunExecutionPermissionAsk || before.Revision != 1 ||
			!authority.AllowsRunAuthorizationFence(run.ID, fence) {
			t.Fatalf("historical preference alone changed the current operation: %+v err=%v", before, err)
		}
	}
	if err := applyPendingThreadPermission(ctx, st, authority, run.ID, lease); err != nil {
		t.Fatal(err)
	}
	full, err := st.GetRunExecutionPermission(ctx, run.ID)
	generation, active := caps.FullAccessGeneration(full)
	if err != nil || !active || full.Revision != 2 || !authority.AllowsThreadFullAccess(pending.Permission, &full) ||
		authority.AllowsRunAuthorizationFence(run.ID, fence) {
		t.Fatalf("live Full did not replace old authority: %+v err=%v", full, err)
	}
	if err := applyPendingThreadPermission(ctx, st, authority, run.ID, lease); err != nil {
		t.Fatal(err)
	}
	retry, err := service.Change(ctx, request)
	if err != nil || !retry.Replayed || !authority.AllowsFullAccessGeneration(full, generation) {
		t.Fatalf("an exact retry rotated the active generation: %+v err=%v", retry, err)
	}
	lower, err := service.Change(ctx, ChangeThreadExecutionPermissionRequest{
		ThreadID: request.ThreadID, Mode: "ask", RequestedBy: "test_operator",
		OperationKey: "live-selection-during-turn-0002", Reason: "require approval immediately",
	})
	if err != nil || !lower.CurrentRunEffect.AppliesToCurrentRun() || caps.AllowsSnapshot(full) {
		t.Fatalf("downgrade left Full active: %+v err=%v", lower, err)
	}
	if retry, err := service.Change(ctx, request); err != nil || !retry.Replayed {
		t.Fatalf("old request was not idempotent: %+v err=%v", retry, err)
	}
	if err := applyPendingThreadPermission(ctx, st, authority, run.ID, lease); err != nil {
		t.Fatal(err)
	}
	current, err := st.GetRunExecutionPermission(ctx, run.ID)
	if err != nil || current.Mode != domain.RunExecutionPermissionAsk || current.Revision != 3 ||
		authority.AllowsThreadFullAccess(pending.Permission, nil) || caps.AllowsSnapshot(full) {
		t.Fatalf("stale replay restored a superseded Full grant: %+v err=%v", current, err)
	}
}
