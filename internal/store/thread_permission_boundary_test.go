package store

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/approval"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolrun"
)

func TestThreadPermissionConcurrentSelectorsKeepLatestBinding(t *testing.T) {
	ctx, st, run, thread, _ := threadFullCDPTestFixture(t)
	defer st.Close()
	if _, err := application.NewRunService(st).Start(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	authority := domain.NewExecutionPermissionRuntimeAuthority()
	caps := domain.ExecutionPermissionRuntimeCapabilities{
		OperatorApprovalEnabled: true, DangerFullAccessEnabled: true, RuntimeAuthority: authority,
	}
	type change struct {
		selected application.ChangeThreadExecutionPermissionResult
		err      error
	}
	for round := range 4 {
		results := make(chan change, 2)
		for _, mode := range []string{"full", "ask"} {
			go func() {
				// The HTTP endpoint creates an independent service per request.
				selected, err := application.NewThreadExecutionPermissionService(st, caps).Change(ctx,
					application.ChangeThreadExecutionPermissionRequest{
						ThreadID: thread.ID, Mode: mode, RequestedBy: "test_operator", ConfirmFull: mode == "full",
						OperationKey: fmt.Sprintf("simultaneous-selection-%d-%s", round, mode), Reason: "change this chat",
					})
				results <- change{selected, err}
			}()
		}
		var full domain.ThreadExecutionPermissionSnapshot
		for range 2 {
			value := <-results
			if value.err != nil || !value.selected.CurrentRunEffect.AppliesToCurrentRun() {
				t.Fatalf("selection did not apply: %+v", value)
			}
			if value.selected.Permission.Mode == domain.RunExecutionPermissionFull {
				full = value.selected.Permission
			}
		}
		current, err := application.NewThreadExecutionPermissionService(st, caps).Inspect(ctx, thread.ID)
		if err != nil || !current.CurrentRunSynchronized ||
			authority.AllowsThreadFullAccess(full, nil) != (current.Permission.ID == full.ID) ||
			!caps.AllowsSnapshot(current.CurrentRunPermission) {
			t.Fatalf("durable and live state diverged: %+v err=%v", current, err)
		}
	}
}

func TestThreadPermissionPendingApprovalSurvivesSelectionAndWithdrawal(t *testing.T) {
	ctx, st, run, thread, _ := threadFullCDPTestFixture(t)
	defer st.Close()
	authority := domain.NewExecutionPermissionRuntimeAuthority()
	service := application.NewThreadExecutionPermissionService(st, domain.ExecutionPermissionRuntimeCapabilities{
		OperatorApprovalEnabled: true, DangerFullAccessEnabled: true, RuntimeAuthority: authority,
	})
	if _, err := application.NewRunService(st).Start(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	// The Run can still report "running" after the request has been shown.
	// A pending record by itself must prevent an upgrade of this operation.
	now := time.Now().UTC()
	proposal, err := st.SaveToolRun(ctx, toolrun.ToolRun{
		ID: "awaiting-original-decision", SessionID: run.SessionID, ToolName: toolrun.ShellTool,
		Status: toolrun.StatusProposed, Command: "echo pending", CreatedAt: now, UpdatedAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	fence, err := authority.IssueRunAuthorizationFence(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	full := selectThreadPermissionForFullCDPTest(t, ctx, service, thread.ID,
		domain.RunExecutionPermissionFull, "pending-review-full-selection")
	if full.CurrentRunEffect != domain.ThreadExecutionPermissionDeferred || !authority.AllowsThreadFullAccess(full.Permission, nil) {
		t.Fatalf("Full changed an unresolved approval boundary: %+v", full)
	}
	if _, applied, err := st.ApplyPendingThreadExecutionPermission(ctx, run.ID, full.Permission.ID, domain.RunExecutionLease{}); err != nil || applied {
		t.Fatalf("an outstanding approval was bypassed: applied=%t err=%v", applied, err)
	}
	selectThreadPermissionForFullCDPTest(t, ctx, service, thread.ID,
		domain.RunExecutionPermissionAsk, "withdraw-unapplied-full-selection")
	current, err := st.GetRunExecutionPermission(ctx, run.ID)
	if err != nil || current.Revision != 1 || current.Mode != domain.RunExecutionPermissionAsk ||
		!authority.AllowsRunAuthorizationFence(run.ID, fence) || authority.AllowsThreadFullAccess(full.Permission, nil) {
		t.Fatalf("withdrawal changed the old grant or retained Full: %+v err=%v", current, err)
	}
	record, err := st.GetApprovalByProposal(ctx, proposal.ID)
	if err != nil || record.RunID != run.ID || record.Status != approval.StatusPending || record.Version != 1 {
		t.Fatalf("permission changes modified a pending decision: %+v err=%v", record, err)
	}
}

func TestSchemaV244KeepsPendingPermissionUntilSafeBoundary(t *testing.T) {
	ctx := t.Context()
	st := openHistoricalTestDatabase(t, filepath.Join(t.TempDir(), "before-live-permission.db"), 243)
	run, thread := preparingThreadPermissionFixture(t, ctx, st)
	service := application.NewThreadExecutionPermissionService(st, domain.ExecutionPermissionRuntimeCapabilities{})
	selected := selectThreadPermissionForFullCDPTest(t, ctx, service, thread.ID,
		domain.RunExecutionPermissionAuto, "v243-selection-during-preparation")
	if selected.CurrentRunEffect != domain.ThreadExecutionPermissionDeferred {
		t.Fatal("the v243 preparation fixture must have a deferred selection")
	}
	if err := st.applyMigrations(ctx, migrationPlan()); err != nil {
		t.Fatal(err)
	}
	if digest, err := sqliteSchemaDigest(ctx, st.db); err != nil || digest != cleanInstallBaselineSchemaSHA256 {
		t.Fatalf("v243 upgrade differs from a clean install: %s err=%v", digest, err)
	}
	before, err := st.GetRunExecutionPermission(ctx, run.ID)
	if err != nil || before.Mode != domain.RunExecutionPermissionAsk || before.Revision != 1 {
		t.Fatalf("migration changed an existing Run policy: %+v err=%v", before, err)
	}
	mission, err := st.GetMission(ctx, run.MissionID)
	if err != nil {
		t.Fatal(err)
	}
	transitionThreadLifecycleFixtureRun(t, ctx, st, mission, run, domain.RunRunning)
	// A running upgrade needs the matching Thread application. A direct
	// append cannot bypass the guard, even with the right mode and actor.
	next, err := before.Next("unbound-running-selection", domain.RunExecutionPermissionAuto, false,
		selected.Permission.RequestedBy, "no application receipt", time.Now().UTC())
	if err != nil {
		t.Fatal(err)
	}
	tx, err := st.db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	err = insertRunExecutionPermissionSnapshotTx(ctx, tx, next)
	_ = tx.Rollback()
	if err == nil {
		t.Fatal("unbound running permission was accepted")
	}
	applied, ok, err := st.ApplyPendingThreadExecutionPermission(ctx, run.ID, selected.Permission.ID, domain.RunExecutionLease{})
	if err != nil || !ok || applied.Mode != domain.RunExecutionPermissionAuto || applied.Revision != 2 {
		t.Fatalf("failed to consume v243 selection: %+v applied=%t err=%v", applied, ok, err)
	}
	assertNoForeignKeyViolations(t, st.db)
}

func TestThreadPermissionBoundaryRequiresLiveOwnerAndLatestSelection(t *testing.T) {
	ctx, st, run, thread, service := threadFullCDPTestFixture(t)
	defer st.Close()
	if _, err := application.NewRunService(st).Start(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	lease := acquireTestRunExecutionLease(t, ctx, st, run.ID)
	turn, err := st.BeginSupervisorTurn(ctx, lease, "work under the selected policy")
	if err != nil {
		t.Fatal(err)
	}
	before, err := st.GetRunExecutionPermission(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	beforeCDP, err := st.GetRunBrowserCDPPermission(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	old := selectThreadPermissionForFullCDPTest(t, ctx, service, thread.ID,
		domain.RunExecutionPermissionAuto, "select-auto-during-turn-0001")
	full := selectThreadPermissionForFullCDPTest(t, ctx, service, thread.ID,
		domain.RunExecutionPermissionFull, "select-full-during-turn-0002")
	if old.CurrentRunEffect != domain.ThreadExecutionPermissionDeferred || full.CurrentRunEffect != domain.ThreadExecutionPermissionDeferred {
		t.Fatal("a selection was applied in the middle of a leased turn")
	}
	if _, ok, err := st.ApplyPendingThreadExecutionPermission(ctx, run.ID, old.Permission.ID, lease); err != nil || ok {
		t.Fatalf("superseded choice was consumed: applied=%t err=%v", ok, err)
	}
	if _, ok, err := st.ApplyPendingThreadExecutionPermission(ctx, run.ID, full.Permission.ID, domain.RunExecutionLease{}); err != nil || ok {
		t.Fatalf("idle request displaced a turn owner: applied=%t err=%v", ok, err)
	}
	staleGeneration, staleOwner := lease, lease
	staleGeneration.Generation++
	staleOwner.OwnerID = "another-owner"
	for _, stale := range []domain.RunExecutionLease{staleGeneration, staleOwner} {
		if _, ok, err := st.ApplyPendingThreadExecutionPermission(ctx, run.ID, full.Permission.ID, stale); ok || apperror.CodeOf(err) != apperror.CodeConflict {
			t.Fatalf("stale lease: applied=%t err=%v", ok, err)
		}
	}
	if _, err := st.db.ExecContext(ctx, `CREATE TRIGGER fail_pending_cdp BEFORE INSERT ON run_browser_cdp_permission_snapshots
		BEGIN SELECT RAISE(ABORT, 'injected CDP write failure'); END`); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := st.ApplyPendingThreadExecutionPermission(ctx, run.ID, full.Permission.ID, lease); err == nil || ok {
		t.Fatalf("partial permission transition after CDP failure: applied=%t err=%v", ok, err)
	}
	if _, err := st.db.ExecContext(ctx, `DROP TRIGGER fail_pending_cdp`); err != nil {
		t.Fatal(err)
	}
	if pending, found, err := st.PendingThreadExecutionPermission(ctx, run.ID); err != nil || !found || pending.ID != full.Permission.ID {
		t.Fatalf("pending selection lost on rollback: %+v found=%t err=%v", pending, found, err)
	}
	var applications int
	if err := st.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM thread_permission_applications").Scan(&applications); err != nil || applications != 0 {
		t.Fatalf("a failed transition left %d receipts: %v", applications, err)
	}

	type result struct {
		applied bool
		err     error
	}
	results := make(chan result, 2)
	for range 2 {
		go func() {
			_, applied, err := st.ApplyPendingThreadExecutionPermission(ctx, run.ID, full.Permission.ID, lease)
			results <- result{applied, err}
		}()
	}
	first, second := <-results, <-results
	if first.err != nil || second.err != nil || first.applied == second.applied {
		t.Fatalf("duplicate boundary should apply once: %+v %+v", first, second)
	}
	permission, err := st.GetRunExecutionPermission(ctx, run.ID)
	if err != nil || permission.Mode != domain.RunExecutionPermissionFull || permission.Revision != 2 {
		t.Fatalf("unexpected Run permission after retry: %+v err=%v", permission, err)
	}
	afterCDP, err := st.GetRunBrowserCDPPermission(ctx, run.ID)
	if err != nil || beforeCDP.ID == afterCDP.ID {
		t.Fatalf("browser permission did not follow the selection: %v", err)
	}
	for _, tc := range []struct {
		from, to, oldBrowser, newBrowser string
		want                             bool
	}{
		{before.ID, permission.ID, beforeCDP.ID, afterCDP.ID, true},
		{permission.ID, before.ID, beforeCDP.ID, afterCDP.ID, false},
		{before.ID, permission.ID, afterCDP.ID, afterCDP.ID, false},
		{before.ID, permission.ID, beforeCDP.ID, beforeCDP.ID, false},
		{before.ID, permission.ID, beforeCDP.ID, "unrelated-browser", false},
	} {
		ok, err := st.AppliedThreadPermissionChange(ctx, run.ID, tc.from, tc.to, tc.oldBrowser, tc.newBrowser)
		if err != nil || ok != tc.want {
			t.Fatalf("live policy receipt matched=%t want=%t err=%v", ok, tc.want, err)
		}
	}
	if _, found, err := st.PendingThreadExecutionPermission(ctx, run.ID); err != nil || found {
		t.Fatalf("consumed selection still pending: found=%t err=%v", found, err)
	}
	if _, err := st.db.ExecContext(ctx, "DELETE FROM thread_permission_applications"); err == nil {
		t.Fatal("running permission receipt was mutable")
	}
	ask := selectThreadPermissionForFullCDPTest(t, ctx, service, thread.ID,
		domain.RunExecutionPermissionAsk, "select-ask-during-turn-0003")
	if ask.CurrentRunEffect != domain.ThreadExecutionPermissionApplied {
		t.Fatalf("downgrade was not immediate: %+v", ask)
	}
	if active, found, err := st.GetRunExecutionLease(ctx, run.ID); err != nil || !found ||
		active.Status != domain.RunExecutionLeaseActive || !sameRunExecutionLease(active, lease) {
		t.Fatalf("downgrade interrupted the Supervisor: %+v found=%t err=%v", active, found, err)
	}
	if cp, found, err := st.GetSupervisorCheckpoint(ctx, run.ID); err != nil || !found || cp.AttemptID != turn.Checkpoint.AttemptID {
		t.Fatalf("downgrade replaced the active turn: %+v err=%v", cp, err)
	}
	assertNoForeignKeyViolations(t, st.db)
}

func TestThreadPermissionBoundaryAfterLeaseReleaseOrCancellation(t *testing.T) {
	for _, cancel := range []bool{false, true} {
		ctx, st, run, thread, service := threadFullCDPTestFixture(t)
		t.Cleanup(func() { _ = st.Close() })
		runs := application.NewRunService(st)
		if _, err := runs.Start(ctx, run.ID); err != nil {
			t.Fatal(err)
		}
		lease := acquireTestRunExecutionLease(t, ctx, st, run.ID)
		auto := selectThreadPermissionForFullCDPTest(t, ctx, service, thread.ID,
			domain.RunExecutionPermissionAuto, "change-before-lease-release-0001")
		if _, _, err := st.ReleaseRunExecutionLease(ctx, lease); err != nil {
			t.Fatal(err)
		}
		if _, ok, err := st.ApplyPendingThreadExecutionPermission(ctx, run.ID, auto.Permission.ID, lease); ok || apperror.CodeOf(err) != apperror.CodeConflict {
			t.Fatalf("released lease remained usable: applied=%t err=%v", ok, err)
		}
		if cancel {
			if _, err := runs.Cancel(ctx, run.ID); err != nil {
				t.Fatal(err)
			}
		}
		_, applied, err := st.ApplyPendingThreadExecutionPermission(ctx, run.ID, auto.Permission.ID, domain.RunExecutionLease{})
		if err != nil || applied == cancel {
			t.Fatalf("idle transition: cancel=%t applied=%t err=%v", cancel, applied, err)
		}
	}
}
