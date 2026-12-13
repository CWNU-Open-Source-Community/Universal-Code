package desktop

import (
	"bytes"
	"context"
	"io"
	"path/filepath"
	"sync"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
	terminalruntime "github.com/CWNU-Open-Source-Community/Universal-Code/internal/terminal"
)

type desktopTerminalBackendStub struct {
	process *desktopTerminalProcessStub
}

func (b *desktopTerminalBackendStub) Name() string {
	return "desktop-terminal-test"
}

func (b *desktopTerminalBackendStub) Available() bool {
	return true
}

func (b *desktopTerminalBackendStub) Start(context.Context,
	terminalruntime.BackendStartRequest,
) (terminalruntime.Process, error) {
	reader, writer := io.Pipe()
	b.process = &desktopTerminalProcessStub{
		reader: reader, writer: writer, wait: make(chan struct{}),
	}
	return b.process, nil
}

type desktopTerminalProcessStub struct {
	mu        sync.Mutex
	reader    *io.PipeReader
	writer    *io.PipeWriter
	input     bytes.Buffer
	wait      chan struct{}
	closeOnce sync.Once
}

func (p *desktopTerminalProcessStub) Read(value []byte) (int, error) {
	return p.reader.Read(value)
}

func (p *desktopTerminalProcessStub) Write(value []byte) (int, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.input.Write(value)
}

func (p *desktopTerminalProcessStub) Resize(int, int) error {
	return nil
}

func (p *desktopTerminalProcessStub) Wait(ctx context.Context) (int, error) {
	select {
	case <-p.wait:
		return 0, nil
	case <-ctx.Done():
		return 0, ctx.Err()
	}
}

func (p *desktopTerminalProcessStub) Close() error {
	p.closeOnce.Do(func() {
		_ = p.writer.Close()
		close(p.wait)
	})
	return nil
}

func (p *desktopTerminalProcessStub) Boundary() terminalruntime.ProcessBoundary {
	return terminalruntime.ProcessBoundary{
		UserOwned: true, JobAssignedAtCreation: true,
		KillOnJobClose: true, Persistent: true,
	}
}

func TestDesktopUserTerminalRequiresCurrentDebugBinding(t *testing.T) {
	ctx := context.Background()
	state, err := store.Open(filepath.Join(t.TempDir(), "desktop-terminal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer state.Close()
	workspaceRoot := filepath.Clean(t.TempDir())
	workspace := store.WorkspaceRecord{
		ID: "workspace-desktop-terminal", Name: "desktop-terminal",
		RootPath: workspaceRoot,
	}
	if err := state.SaveWorkspace(ctx, workspace); err != nil {
		t.Fatal(err)
	}
	_, run, err := application.NewRunService(state).Create(ctx,
		application.CreateRunRequest{
			Goal: "debug through the user terminal", Profile: "code",
			WorkspaceID: workspace.ID, Budget: domain.Budget{MaxTurns: 2},
		})
	if err != nil {
		t.Fatal(err)
	}
	backend := &desktopTerminalBackendStub{}
	manager, err := terminalruntime.NewManager(backend, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Shutdown()
	capabilities := domain.ExecutionPermissionRuntimeCapabilities{
		OperatorApprovalEnabled: true, DangerFullAccessEnabled: true,
		RuntimeAuthority: domain.NewExecutionPermissionRuntimeAuthority(),
	}
	service, err := newDesktopUserTerminalService(state, manager, capabilities)
	if err != nil {
		t.Fatal(err)
	}
	start := DesktopTerminalStartRequest{
		ProtocolVersion: DesktopUserTerminalProtocolVersion,
		RunID:           run.ID, Columns: 100, Rows: 30,
		ConfirmDebugBoundary: true,
	}
	if _, err := service.Start(ctx, start); err == nil {
		t.Fatal("preview interaction started a user terminal")
	}
	if _, err := application.NewRunExecutionProfileService(state).Change(ctx,
		application.ChangeRunExecutionProfileRequest{
			RunID: run.ID, Profile: "local",
			OperationKey: "desktop-terminal-profile-0001",
			RequestedBy:  "test_operator", Reason: "prepare local debug",
		}); err != nil {
		t.Fatal(err)
	}
	if _, err := application.NewRunExecutionInteractionService(state).Change(ctx,
		application.ChangeRunExecutionInteractionRequest{
			RunID: run.ID, Mode: "debug", Trust: "trusted",
			OperationKey: "desktop-terminal-interaction-0001",
			RequestedBy:  "test_operator", Reason: "user-owned debug terminal",
			ConfirmWorkspaceTrust: true, ConfirmDebugBoundary: true,
		}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Start(ctx, start); err == nil {
		t.Fatal("debug interaction without explicit Full activation started a user terminal")
	}
	permissionService := application.NewRunExecutionPermissionService(
		state, capabilities)
	if _, err := permissionService.Change(ctx,
		application.ChangeRunExecutionPermissionRequest{
			RunID: run.ID, Mode: string(domain.RunExecutionPermissionFull),
			OperationKey: "desktop-terminal-permission-0001",
			RequestedBy:  "test_operator",
			Reason:       "enable user-owned debug terminal",
			ConfirmFull:  true,
		}); err != nil {
		t.Fatal(err)
	}
	selected, err := state.GetRunExecutionPermission(ctx, run.ID)
	if err != nil || selected.ProtocolVersion != domain.RunApprovalPermissionProtocolVersion ||
		selected.Mode != domain.RunExecutionPermissionFull {
		t.Fatalf("current terminal preference=%#v err=%v", selected, err)
	}
	if _, activated := capabilities.RuntimeAuthority.AllowsFullAccess(selected); !activated {
		t.Fatal("terminal fixture did not activate Full in the shared runtime authority")
	}
	session, err := service.Start(ctx, start)
	if err != nil {
		t.Fatal(err)
	}
	if session.RunID != run.ID || session.State != "running" ||
		!session.UserOwned || session.AgentInputDefault ||
		!session.JobAssignedAtCreation || !session.KillOnJobClose ||
		!session.Persistent || !session.ProcessLocal ||
		session.RawOutputPersisted {
		t.Fatalf("unexpected desktop terminal session: %#v", session)
	}
	written, err := service.Write(ctx, DesktopTerminalWriteRequest{
		ProtocolVersion: DesktopUserTerminalProtocolVersion,
		SessionID:       session.SessionID, Data: "go test\r", UserConfirmed: true,
	})
	if err != nil || written.BytesWritten != len("go test\r") {
		t.Fatalf("write result=%#v err=%v", written, err)
	}
	backend.process.mu.Lock()
	input := backend.process.input.String()
	backend.process.mu.Unlock()
	if input != "go test\r" {
		t.Fatalf("terminal input=%q", input)
	}
	if _, err := permissionService.Change(ctx,
		application.ChangeRunExecutionPermissionRequest{
			RunID: run.ID, Mode: string(domain.RunExecutionPermissionAsk),
			OperationKey: "desktop-terminal-permission-0002",
			RequestedBy:  "test_operator", Reason: "leave maximum access",
		}); err != nil {
		t.Fatal(err)
	}
	if count := service.reconcileBindings(ctx); count != 1 {
		t.Fatalf("permission reconciliation closed %d sessions", count)
	}
	if _, err := service.Get(ctx, session.SessionID); err == nil {
		t.Fatal("terminal remained available after its permission binding changed")
	}
	if _, err := permissionService.Change(ctx,
		application.ChangeRunExecutionPermissionRequest{
			RunID: run.ID, Mode: string(domain.RunExecutionPermissionFull),
			OperationKey: "desktop-terminal-permission-0003",
			RequestedBy:  "test_operator",
			Reason:       "restore maximum access",
			ConfirmFull:  true,
		}); err != nil {
		t.Fatal(err)
	}
	session, err = service.Start(ctx, start)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := application.NewRunExecutionInteractionService(state).Change(ctx,
		application.ChangeRunExecutionInteractionRequest{
			RunID: run.ID, Mode: "preview", Trust: "untrusted",
			OperationKey: "desktop-terminal-interaction-0002",
			RequestedBy:  "test_operator", Reason: "leave debug mode",
		}); err != nil {
		t.Fatal(err)
	}
	if count := service.reconcileBindings(ctx); count != 1 {
		t.Fatalf("stale binding reconciliation closed %d sessions", count)
	}
	if _, err := service.Get(ctx, session.SessionID); err == nil {
		t.Fatal("terminal remained available after its interaction binding changed")
	}
	if _, err := application.NewRunExecutionInteractionService(state).Change(ctx,
		application.ChangeRunExecutionInteractionRequest{
			RunID: run.ID, Mode: "debug", Trust: "trusted",
			OperationKey: "desktop-terminal-interaction-0003",
			RequestedBy:  "test_operator", Reason: "return to debug mode",
			ConfirmWorkspaceTrust: true, ConfirmDebugBoundary: true,
		}); err != nil {
		t.Fatal(err)
	}
	second, err := service.Start(ctx, start)
	if err != nil {
		t.Fatal(err)
	}
	workspace.RootPath = filepath.Clean(t.TempDir())
	if err := state.SaveWorkspace(ctx, workspace); err != nil {
		t.Fatal(err)
	}
	if count := service.reconcileBindings(ctx); count != 1 {
		t.Fatalf("Workspace root reconciliation closed %d sessions", count)
	}
	if _, err := service.Get(ctx, second.SessionID); err == nil {
		t.Fatal("terminal remained available after its Workspace root changed")
	}
	third, err := service.Start(ctx, start)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := application.NewRunService(state).Cancel(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	if count := service.reconcileBindings(ctx); count != 1 {
		t.Fatalf("terminal Run reconciliation closed %d sessions", count)
	}
	if _, err := service.Get(ctx, third.SessionID); err == nil {
		t.Fatal("terminal remained available after its Run terminated")
	}
	if count := service.reconcileBindings(ctx); count != 0 {
		t.Fatalf("terminal reconciliation was not idempotent: %d", count)
	}
}

func TestDesktopTerminalFullActivationIsProcessLocalAndCannotReviveSession(t *testing.T) {
	ctx := context.Background()
	state, err := store.Open(filepath.Join(t.TempDir(), "desktop-current-terminal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer state.Close()
	workspace := store.WorkspaceRecord{ID: "workspace-terminal-current", Name: "terminal",
		RootPath: filepath.Clean(t.TempDir())}
	if err := state.SaveWorkspace(ctx, workspace); err != nil {
		t.Fatal(err)
	}
	_, run, err := application.NewRunService(state).Create(ctx, application.CreateRunRequest{
		Goal: "explicit user terminal", Profile: "code", WorkspaceID: workspace.ID, Budget: domain.Budget{MaxTurns: 2}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := application.NewRunExecutionProfileService(state).Change(ctx, application.ChangeRunExecutionProfileRequest{
		RunID: run.ID, Profile: "local", OperationKey: "terminal-live-profile", RequestedBy: "test_operator", Reason: "local terminal"}); err != nil {
		t.Fatal(err)
	}
	if _, err := application.NewRunExecutionInteractionService(state).Change(ctx, application.ChangeRunExecutionInteractionRequest{
		RunID: run.ID, Mode: "debug", Trust: "trusted", OperationKey: "terminal-live-interaction", RequestedBy: "test_operator",
		Reason: "explicit user terminal", ConfirmWorkspaceTrust: true, ConfirmDebugBoundary: true}); err != nil {
		t.Fatal(err)
	}
	capabilities := domain.ExecutionPermissionRuntimeCapabilities{
		OperatorApprovalEnabled: true, DangerFullAccessEnabled: true, RuntimeAuthority: domain.NewExecutionPermissionRuntimeAuthority()}
	if _, err := application.NewRunExecutionPermissionService(state, capabilities).Change(ctx, application.ChangeRunExecutionPermissionRequest{
		RunID: run.ID, Mode: "full", OperationKey: "terminal-live-full", RequestedBy: "test_operator", Reason: "activate terminal", ConfirmFull: true}); err != nil {
		t.Fatal(err)
	}
	permission, err := state.GetRunExecutionPermission(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	start := DesktopTerminalStartRequest{ProtocolVersion: DesktopUserTerminalProtocolVersion, RunID: run.ID, ConfirmDebugBoundary: true}
	coldBackend := &desktopTerminalBackendStub{}
	coldManager, err := terminalruntime.NewManager(coldBackend, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer coldManager.Shutdown()
	coldCapabilities := capabilities
	coldCapabilities.RuntimeAuthority = domain.NewExecutionPermissionRuntimeAuthority()
	cold, err := newDesktopUserTerminalService(state, coldManager, coldCapabilities)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cold.Start(ctx, start); err == nil || coldBackend.process != nil {
		t.Fatalf("cold Full started: %v", err)
	}
	backend := &desktopTerminalBackendStub{}
	manager, err := terminalruntime.NewManager(backend, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer manager.Shutdown()
	service, err := newDesktopUserTerminalService(state, manager, capabilities)
	if err != nil {
		t.Fatal(err)
	}
	unconfirmed := start
	unconfirmed.ConfirmDebugBoundary = false
	if _, err := service.Start(ctx, unconfirmed); err == nil || backend.process != nil {
		t.Fatalf("missing terminal confirmation started: %v", err)
	}
	session, err := service.Start(ctx, start)
	if err != nil {
		t.Fatal(err)
	}
	capabilities.RuntimeAuthority.RevokeRun(run.ID)
	if _, err := capabilities.RuntimeAuthority.ActivateRunFullAccess(permission); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Write(ctx, DesktopTerminalWriteRequest{ProtocolVersion: DesktopUserTerminalProtocolVersion,
		SessionID: session.SessionID, Data: "must not execute\r", UserConfirmed: true}); err == nil {
		t.Fatal("reactivation revived old session")
	}
	backend.process.mu.Lock()
	input := backend.process.input.String()
	backend.process.mu.Unlock()
	if input != "" {
		t.Fatalf("stale native input=%q", input)
	}
	if _, err := service.Get(ctx, session.SessionID); err == nil {
		t.Fatal("stale session survived denial")
	}
	next, err := service.Start(ctx, start)
	if err != nil {
		t.Fatalf("fresh explicit start after activation: %v", err)
	}
	capabilities.RuntimeAuthority.RevokeRun(run.ID)
	if count := service.reconcileBindings(ctx); count != 1 {
		t.Fatalf("runtime-only revocation closed=%d", count)
	}
	if _, err := service.Get(ctx, next.SessionID); err == nil {
		t.Fatal("runtime-only revoked session survived reconciliation")
	}
}
