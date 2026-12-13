package store

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
)

func TestRunBrowserCDPPermissionIsImmutableIdempotentAndFullGated(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "run-browser-cdp-permission.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	_, run, err := application.NewRunService(st).Create(ctx,
		application.CreateRunRequest{
			Goal: "select a browser CDP permission mode", Profile: "code",
			Budget: domain.Budget{MaxTurns: 2},
		})
	if err != nil {
		t.Fatal(err)
	}
	capabilities := domain.BrowserCDPPermissionRuntimeCapabilities{
		ControlEnabled: true, FullDebugEnabled: true,
	}
	executionCapabilities := domain.ExecutionPermissionRuntimeCapabilities{
		OperatorApprovalEnabled: true, DangerFullAccessEnabled: true,
		RuntimeAuthority: domain.NewExecutionPermissionRuntimeAuthority(),
	}
	service := application.NewRunBrowserCDPPermissionServiceWithExecutionCapabilities(st, capabilities, executionCapabilities)
	initial, err := service.Current(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if initial.Mode != domain.RunBrowserCDPPermissionRestricted || initial.Revision != 1 ||
		initial.TransportEnabled || initial.BrowserStartAuthorized ||
		initial.RuntimeAuthorized || initial.CapabilityGrant {
		t.Fatalf("unexpected initial browser CDP permission: %+v", initial)
	}
	request := application.ChangeRunBrowserCDPPermissionRequest{
		RunID: run.ID, Mode: string(domain.RunBrowserCDPPermissionFullDebug),
		OperationKey: "browser-cdp-permission-operation-0001",
		RequestedBy:  "test_operator", Reason: "test complete debug CDP",
		ConfirmFullCDPDebug: true,
	}
	if _, err := service.Change(ctx, request); apperror.CodeOf(err) != apperror.CodePolicyDenied {
		t.Fatalf("full CDP bypassed current Full activation: %v", err)
	}
	executionPermissions := application.NewRunExecutionPermissionService(st, executionCapabilities)
	if _, err := executionPermissions.Change(ctx,
		application.ChangeRunExecutionPermissionRequest{
			RunID: run.ID, Mode: string(domain.RunExecutionPermissionFull),
			OperationKey: "browser-cdp-debug-execution-permission-0001",
			RequestedBy:  "test_operator", Reason: "activate current Full in this process",
			ConfirmFull: true,
		}); err != nil {
		t.Fatal(err)
	}
	defaulted, err := service.Current(ctx, run.ID)
	if err != nil || defaulted.Mode != domain.RunBrowserCDPPermissionFullDebug ||
		defaulted.Revision != 2 {
		t.Fatalf("Full preference did not atomically default Full CDP on: %+v err=%v",
			defaulted, err)
	}
	if _, err := service.Change(ctx,
		application.ChangeRunBrowserCDPPermissionRequest{
			RunID: run.ID, Mode: string(domain.RunBrowserCDPPermissionRestricted),
			OperationKey: "browser-cdp-permission-disable-0002",
			RequestedBy:  "test_operator", Reason: "exercise the explicit CDP sub-switch",
		}); err != nil {
		t.Fatal(err)
	}
	selected, err := service.Change(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	if selected.Replayed || selected.Permission.Revision != 4 ||
		selected.Permission.Mode != domain.RunBrowserCDPPermissionFullDebug ||
		selected.Permission.TransportEnabled || selected.Permission.BrowserStartAuthorized ||
		selected.Permission.RuntimeAuthorized || selected.Permission.CapabilityGrant {
		t.Fatalf("unexpected selected browser CDP permission: %+v", selected)
	}
	replayed, err := service.Change(ctx, request)
	if err != nil || !replayed.Replayed ||
		replayed.Permission.ID != selected.Permission.ID {
		t.Fatalf("browser CDP replay changed result: %+v err=%v", replayed, err)
	}
	request.Mode = string(domain.RunBrowserCDPPermissionRestricted)
	request.ConfirmFullCDPDebug = false
	if _, err := service.Change(ctx, request); apperror.CodeOf(err) != apperror.CodeConflict {
		t.Fatalf("reused browser CDP operation key error=%v", err)
	}
	for _, statement := range []string{
		`UPDATE run_browser_cdp_permission_snapshots SET transport_enabled = 1 WHERE id = ?`,
		`DELETE FROM run_browser_cdp_permission_snapshots WHERE id = ?`,
	} {
		if _, err := st.db.ExecContext(ctx, statement, selected.Permission.ID); err == nil {
			t.Fatalf("immutable browser CDP permission statement succeeded: %s", statement)
		}
	}
	eventList, err := st.ListRunEvents(ctx, run.ID)
	if err != nil || len(eventList) == 0 ||
		eventList[len(eventList)-1].Type != events.RunBrowserCDPPermissionSelectedEvent {
		t.Fatalf("browser CDP permission event missing: events=%#v err=%v", eventList, err)
	}
}

func TestSchemaV91BackfillsRestrictedBrowserCDPPermission(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schema-v90-browser-cdp-permission.db")
	st := openHistoricalTestDatabase(t, path+".seed.db", 177)

	ctx := context.Background()
	_, run, err := newMigrationFixtureRunService(t, st).Create(ctx, application.CreateRunRequest{
		Goal: "legacy v90 Run", Profile: "review",
		Budget: domain.Budget{MaxTurns: 2},
	})
	if err != nil {
		t.Fatal(err)
	}
	historical := historicalTestDatabaseFromSeed(t, st, path, 90)
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st = historical
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	permission, err := upgraded.GetRunBrowserCDPPermission(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	if permission.Mode != domain.RunBrowserCDPPermissionRestricted ||
		permission.Revision != 1 || permission.RequestedBy != "schema_v91" ||
		permission.TransportEnabled || permission.BrowserStartAuthorized ||
		permission.RuntimeAuthorized || permission.CapabilityGrant {
		t.Fatalf("unexpected v91 compatibility browser CDP permission: %+v", permission)
	}
	if version, err := upgraded.SchemaVersion(ctx); err != nil ||
		version != LatestSchemaVersion {
		t.Fatalf("schema version=%d err=%v", version, err)
	}
}
