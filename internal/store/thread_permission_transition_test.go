package store

import (
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

func TestThreadPermissionAppliesInIdleRunningChat(t *testing.T) {
	ctx, st, run, thread, service := threadFullCDPTestFixture(t)
	defer st.Close()
	if _, err := application.NewRunService(st).Start(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	before, err := st.GetRunExecutionPermission(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range []domain.RunExecutionPermissionMode{
		domain.RunExecutionPermissionAuto, domain.RunExecutionPermissionFull, domain.RunExecutionPermissionAsk,
	} {
		result, err := service.Change(ctx, application.ChangeThreadExecutionPermissionRequest{
			ThreadID: thread.ID, Mode: string(mode), OperationKey: "select-running-idle-" + string(mode),
			RequestedBy: "test_operator", Reason: "apply to this chat", ConfirmFull: mode == domain.RunExecutionPermissionFull,
		})
		if err != nil || result.CurrentRunID != run.ID || result.CurrentRunEffect != domain.ThreadExecutionPermissionApplied {
			t.Fatalf("expected %s on the current Run, got %q err=%v", mode, result.CurrentRunEffect, err)
		}
		after, err := st.GetRunExecutionPermission(ctx, run.ID)
		if err != nil || after.Revision != before.Revision+1 || after.Mode != mode || after.ID == before.ID {
			t.Fatalf("permission changed incorrectly: before=%+v after=%+v err=%v", before, after, err)
		}
		browser, err := st.GetRunBrowserCDPPermission(ctx, run.ID)
		if err != nil || (browser.Mode == domain.RunBrowserCDPPermissionFullDebug) != (mode == domain.RunExecutionPermissionFull) {
			t.Fatalf("unexpected CDP sub-switch for %s: %+v err=%v", mode, browser, err)
		}
		before = after
	}
	assertNoForeignKeyViolations(t, st.db)
}
