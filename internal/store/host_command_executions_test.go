package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runner"
)

func TestLegacyHostCommandExecutionAuditSurvivesUpgradeWithoutNewExecution(
	t *testing.T,
) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "host-execution.db")
	st := openHistoricalTestDatabase(t, path, 141)

	defer st.Close()
	intent, environment := hostExecutionStoreIntent(t, ctx, st)
	replayed, err := seedHistoricalHostExecutionIntent(ctx, st, intent)
	if err != nil || replayed {
		t.Fatalf("prepare replayed=%v err=%v", replayed, err)
	}
	retry := intent
	retry.CreatedAt = retry.CreatedAt.Add(time.Minute)
	replayed, err = seedHistoricalHostExecutionIntent(ctx, st, retry)
	if err != nil || !replayed {
		t.Fatalf("prepare replay replayed=%v err=%v", replayed, err)
	}
	conflict := intent
	conflict.RequestedBy = "another_operator"
	if _, err := seedHistoricalHostExecutionIntent(
		ctx, st, conflict); apperror.CodeOf(err) != apperror.CodeConflict {
		t.Fatalf("conflicting intent error=%v", err)
	}
	reused := hostExecutionStoreIntentWithPurpose(
		t, intent, environment, "different exact command purpose")
	if _, err := seedHistoricalHostExecutionIntent(
		ctx, st, reused); apperror.CodeOf(err) != apperror.CodeConflict {
		t.Fatalf("reused operation key error=%v", err)
	}

	var storedIntentText string
	err = st.db.QueryRowContext(ctx, `SELECT executable_path || argv_json ||
		working_directory || environment_keys_json || purpose
		FROM host_command_execution_intents WHERE request_id = ?`,
		intent.RequestID).Scan(&storedIntentText)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range environment {
		if strings.Contains(storedIntentText, entry) {
			t.Fatalf("environment value was persisted in host intent: %q", entry)
		}
	}

	rawOutput := []byte("host-output-must-remain-transient")
	rawDigest := sha256.Sum256(rawOutput)
	emptyDigest := sha256.Sum256(nil)
	startedAt := time.Date(2026, 7, 30, 14, 0, 0, 0, time.UTC)
	savedReceipt := runner.HostExecutionReceipt{
		ProtocolVersion: runner.HostCommandReceiptProtocolVersion,
		PolicyVersion:   runner.HostExecutionPolicyVersion, RequestID: intent.RequestID,
		Backend:             "test-host-backend",
		StdoutObservedBytes: int64(len(rawOutput)), StdoutCapturedBytes: len(rawOutput),
		StdoutPrefixSHA256: hex.EncodeToString(rawDigest[:]),
		StderrPrefixSHA256: hex.EncodeToString(emptyDigest[:]),
		StartedAt:          startedAt, CompletedAt: startedAt.Add(time.Second),
		TreeReaped: true, NonSandboxed: true,
		JobAssignedAtCreation: true, KillOnJobClose: true,
		ActiveProcessLimit: runner.MaxHostActiveProcesses,
		JobMemoryLimit:     runner.MaxHostProcessMemoryBytes,
		StdinClosed:        true, NetworkRequested: true,
		ProductExecutionEnabled: true,
	}
	receipt, replayed, err := seedHistoricalHostExecutionReceipt(ctx, st, intent, savedReceipt)
	if err != nil || replayed {
		t.Fatalf("record replayed=%v receipt=%+v err=%v",
			replayed, receipt, err)
	}
	loaded, found, err := st.GetHostExecutionReceipt(ctx, intent.RequestID)
	if err != nil || !found || loaded != receipt {
		t.Fatalf("loaded found=%v receipt=%+v err=%v", found, loaded, err)
	}
	_, replayed, err = seedHistoricalHostExecutionReceipt(ctx, st, intent, savedReceipt)
	if err != nil || !replayed {
		t.Fatalf("result replay replayed=%v err=%v", replayed, err)
	}
	// Retained records cross the real upgrade. The old new-intent writer has
	// been deleted from production; both intent and receipt remain immutable history.
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	retained, found, err := st.GetHostExecutionIntentByOperation(ctx, intent.RunID, intent.OperationKeyDigest)
	if err != nil || !found || !hostExecutionIntentsEqual(retained, intent) {
		t.Fatalf("legacy operation changed across upgrade: %+v %v %v", retained, found, err)
	}
	if _, found, err := st.GetHostExecutionReceipt(ctx, intent.RequestID); err != nil || !found {
		t.Fatalf("historical receipt was lost across upgrade: %v %v", found, err)
	}
	if _, _, err := st.GetHostExecutionIntentByOperation(ctx, "unrelated-run", intent.OperationKeyDigest); apperror.CodeOf(err) != apperror.CodeConflict {
		t.Fatalf("operation crossed Runs: %v", err)
	}
	if _, err := application.NewRunExecutionPermissionService(st, domain.ExecutionPermissionRuntimeCapabilities{}).Change(ctx, application.ChangeRunExecutionPermissionRequest{RunID: intent.RunID, Mode: "ask", OperationKey: "legacy-host-now-ask", RequestedBy: "test_operator"}); err != nil {
		t.Fatal(err)
	}

	var storedReceiptText string
	err = st.db.QueryRowContext(ctx, `SELECT request_id || backend ||
		stdout_prefix_sha256 || stderr_prefix_sha256
		FROM host_command_execution_receipts WHERE request_id = ?`,
		intent.RequestID).Scan(&storedReceiptText)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(storedReceiptText, string(rawOutput)) {
		t.Fatal("raw host command output was persisted")
	}
	for _, statement := range []string{
		`UPDATE host_command_execution_intents
			SET requested_by = 'tampered' WHERE request_id = ?`,
		`DELETE FROM host_command_execution_intents WHERE request_id = ?`,
		`UPDATE host_command_execution_operations
			SET requested_by = 'tampered' WHERE request_id = ?`,
		`DELETE FROM host_command_execution_operations WHERE request_id = ?`,
		`UPDATE host_command_execution_receipts
			SET exit_code = 99 WHERE request_id = ?`,
		`DELETE FROM host_command_execution_receipts WHERE request_id = ?`,
	} {
		if _, err := st.db.ExecContext(
			ctx, statement, intent.RequestID); err == nil {
			t.Fatalf("immutable host execution statement succeeded: %s",
				statement)
		}
	}
	runEvents, err := st.ListRunEvents(ctx, intent.RunID)
	if err != nil {
		t.Fatal(err)
	}
	var prepared, completed int
	for _, event := range runEvents {
		switch event.Type {
		case events.HostCommandExecutionPreparedEvent:
			prepared++
		case events.HostCommandExecutionCompletedEvent:
			completed++
		}
	}
	if prepared != 1 || completed != 1 {
		t.Fatalf("host execution events prepared=%d completed=%d",
			prepared, completed)
	}
}

func TestSchemaV90AddsHostCommandExecutionAudit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "schema-v89-host-execution.db")
	st := openHistoricalTestDatabase(t, path, 89)

	ctx := context.Background()
	// The immutable historical prefix above is the upgrade input.
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	upgraded, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer upgraded.Close()
	if version, err := upgraded.SchemaVersion(ctx); err != nil ||
		version != LatestSchemaVersion {
		t.Fatalf("schema version=%d err=%v", version, err)
	}
	for _, table := range []string{
		"host_command_execution_intents",
		"host_command_execution_operations",
		"host_command_execution_receipts",
	} {
		var count int
		if err := upgraded.db.QueryRowContext(ctx,
			`SELECT COUNT(*) FROM sqlite_master
				WHERE type = 'table' AND name = ?`,
			table).Scan(&count); err != nil || count != 1 {
			t.Fatalf("table %s count=%d err=%v", table, count, err)
		}
	}
}

func hostExecutionStoreIntent(
	t *testing.T,
	ctx context.Context,
	st *SQLiteStore,
) (runner.HostExecutionIntent, []string) {
	t.Helper()
	workspaceRoot := filepath.Clean(t.TempDir())
	workspace := WorkspaceRecord{
		ID: "workspace-host-execution", Name: "host-execution",
		RootPath: workspaceRoot,
	}
	if err := st.SaveWorkspace(ctx, workspace); err != nil {
		t.Fatal(err)
	}
	mission, runRecord, err := newMigrationFixtureRunService(t, st).Create(ctx,
		application.CreateRunRequest{
			Goal: "audit one non-sandboxed host command", Profile: "code",
			WorkspaceID: workspace.ID,
			Budget:      domain.Budget{MaxTurns: 2},
		})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := application.NewRunExecutionProfileService(st).Change(
		ctx, application.ChangeRunExecutionProfileRequest{
			RunID: runRecord.ID, Profile: "local",
			OperationKey: "host-execution-profile-0001",
			RequestedBy:  "test_operator", Reason: "prepare host command",
		})
	if err != nil {
		t.Fatal(err)
	}
	interaction, err := application.NewRunExecutionInteractionService(st).
		Change(ctx, application.ChangeRunExecutionInteractionRequest{
			RunID: runRecord.ID, Mode: "controlled", Trust: "trusted",
			OperationKey: "host-execution-interaction-0001",
			RequestedBy:  "test_operator", Reason: "trusted test workspace",
			ConfirmWorkspaceTrust: true,
		})
	if err != nil {
		t.Fatal(err)
	}
	version, err := st.SchemaVersion(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var permission domain.RunExecutionPermissionSnapshot
	if version < 178 {
		permission, err = seedHistoricalHostPermission(ctx, st, runRecord.ID, domain.RunExecutionPermissionFullAccess)
		if err != nil {
			t.Fatal(err)
		}
	} else {
		selected, err := application.NewRunExecutionPermissionService(st,
			domain.ExecutionPermissionRuntimeCapabilities{
				OperatorApprovalEnabled: true, DangerFullAccessEnabled: true,
				RuntimeAuthority: domain.NewExecutionPermissionRuntimeAuthority(),
			}).Change(ctx, application.ChangeRunExecutionPermissionRequest{
			RunID: runRecord.ID, Mode: string(domain.RunExecutionPermissionFull),
			OperationKey: "host-execution-permission-0001",
			RequestedBy:  "test_operator", Reason: "test non-sandboxed command", ConfirmFull: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		permission = selected.Permission
	}
	environment := []string{
		"PATH=" + filepath.Join(workspaceRoot, "bin"),
		"HOME=" + filepath.Join(workspaceRoot, "home"),
	}
	spec, err := runner.NewHostCommandSpec(runner.HostCommandSpecRequest{
		ExecutablePath:      filepath.Join(workspaceRoot, "tool.exe"),
		ExecutableSHA256:    strings.Repeat("a", 64),
		Argv:                []string{"test", "./..."},
		WorkingDirectory:    workspaceRoot,
		Environment:         environment,
		NetworkIntent:       runner.HostNetworkIntentHost,
		TimeoutMilliseconds: (30 * time.Second).Milliseconds(),
		Purpose:             "run an explicitly confirmed host test",
	})
	if err != nil {
		t.Fatal(err)
	}
	intent := runner.HostExecutionIntent{
		ProtocolVersion: runner.HostCommandIntentProtocolVersion, PolicyVersion: runner.HostExecutionPolicyVersion,
		OperationKeyDigest: strings.Repeat("b", 64), RunID: runRecord.ID, MissionID: mission.ID,
		SessionID: runRecord.SessionID, WorkspaceID: workspace.ID,
		InteractionSnapshotID: interaction.Interaction.ID, InteractionRevision: interaction.Interaction.Revision,
		ExecutionProfileRevision: profile.Profile.Revision, PermissionSnapshotID: permission.ID,
		PermissionRevision: permission.Revision, PermissionMode: permission.Mode,
		Spec: spec, RequestedBy: "test_operator", NonSandboxed: true,
		CreatedAt: time.Date(2026, 7, 30, 13, 0, 0, 0, time.UTC),
	}
	intent.RequestID = runner.HostExecutionRequestID(intent.RunID, intent.OperationKeyDigest, spec.Fingerprint)
	if err := intent.Validate(); err != nil {
		t.Fatal(err)
	}
	return intent, environment
}

func hostExecutionStoreIntentWithPurpose(
	t *testing.T,
	base runner.HostExecutionIntent,
	environment []string,
	purpose string,
) runner.HostExecutionIntent {
	t.Helper()
	spec, err := runner.NewHostCommandSpec(runner.HostCommandSpecRequest{
		ExecutablePath:   base.Spec.ExecutablePath,
		ExecutableSHA256: base.Spec.ExecutableSHA256,
		Argv:             base.Spec.Argv, WorkingDirectory: base.Spec.WorkingDirectory,
		Environment: environment, NetworkIntent: base.Spec.NetworkIntent,
		TimeoutMilliseconds: base.Spec.TimeoutMilliseconds, Purpose: purpose,
	})
	if err != nil {
		t.Fatal(err)
	}
	changed := base
	changed.Spec = spec
	changed.RequestID = runner.HostExecutionRequestID(
		changed.RunID, changed.OperationKeyDigest, spec.Fingerprint)
	if err := changed.Validate(); err != nil {
		t.Fatal(err)
	}
	return changed
}
