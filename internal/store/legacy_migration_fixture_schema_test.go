package store

import (
	"encoding/json"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/commandruntimeadapter"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runmutation"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

// Compare all persisted schema objects, including constraints and triggers.
// SQLite quotes renamed table identifiers and retains formatting differences
// after DROP COLUMN; neither changes the restored contract.
func legacyFixtureSchema(t testing.TB, state *SQLiteStore) map[string]string {
	t.Helper()
	rows, err := state.db.QueryContext(t.Context(), `SELECT type, name, sql FROM sqlite_schema
		WHERE name NOT LIKE 'sqlite\_%' ESCAPE '\' ORDER BY type,name`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	result := map[string]string{}
	var names []string
	for rows.Next() {
		var kind, name, statement string
		if err := rows.Scan(&kind, &name, &statement); err != nil {
			t.Fatal(err)
		}
		result[kind+":"+name] = statement
		names = append(names, name)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	for key, statement := range result {
		for _, name := range names {
			statement = strings.ReplaceAll(statement, `"`+name+`"`, name)
		}
		statement = strings.Join(strings.Fields(statement), " ")
		statement = strings.NewReplacer("( ", "(", " )", ")", ", ", ",", " ,", ",").Replace(statement)
		result[key] = statement
	}
	return result
}

func legacyFixtureRows(t testing.TB, state *SQLiteStore, table string) [][]any {
	t.Helper()
	rows, err := state.db.QueryContext(t.Context(), "SELECT rowid,* FROM "+table+" ORDER BY rowid")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	columns, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	var result [][]any
	for rows.Next() {
		values := make([]any, len(columns))
		pointers := make([]any, len(columns))
		for i := range values {
			pointers[i] = &values[i]
		}
		if err := rows.Scan(pointers...); err != nil {
			t.Fatal(err)
		}
		result = append(result, values)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return result
}

func TestLegacyFixtureRejectsPrivateRejectionBeforeSchemaOrLedgerMutation(t *testing.T) {
	f := newProviderReplayFixture(t)
	f.start(t)
	reason, err := domain.NewSupervisorToolRequestRepairReason(0, "browser action protocol version is invalid")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.RecordSupervisorProtocolFailure(t.Context(), f.turn.Checkpoint, f.attempt, rejectedTestResponse(), reason, true); err != nil {
		t.Fatal(err)
	}
	beforeSchema := legacyFixtureSchema(t, f.store)
	beforeRows := legacyFixtureRows(t, f.store, "run_supervisor_tool_rejections")
	if len(beforeRows) != 1 {
		t.Fatal("missing actual rejected-request fixture")
	}
	beforeLedger, err := f.store.loadAppliedMigrations(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	target := openHistoricalTestDatabase(t, filepath.Join(t.TempDir(), "rejected-import.db"), 156)
	targetSchema := legacyFixtureSchema(t, target)
	targetRows := runSeedBoundaryRows(t, target)
	if err := copyHistoricalFixtureData(t.Context(), f.store, target); err == nil || !strings.Contains(err.Error(), "run_supervisor_tool_rejections") {
		t.Fatalf("historical import did not reject incompatible run_supervisor_tool_rejections: %v", err)
	}
	if !reflect.DeepEqual(legacyFixtureSchema(t, target), targetSchema) || !reflect.DeepEqual(runSeedBoundaryRows(t, target), targetRows) {
		t.Fatal("rejected import changed the historical destination")
	}
	if after := legacyFixtureSchema(t, f.store); !reflect.DeepEqual(after, beforeSchema) {
		t.Fatal("rejected import changed main schema")
	}
	if after := legacyFixtureRows(t, f.store, "run_supervisor_tool_rejections"); !reflect.DeepEqual(after, beforeRows) {
		t.Fatal("rejected import changed diagnostic bytes or row identity")
	}
	if after, err := f.store.loadAppliedMigrations(t.Context()); err != nil || !reflect.DeepEqual(after, beforeLedger) {
		t.Fatalf("rejected import changed migration ledger: %v", err)
	}
}

func TestLegacyFixtureRestoresExactV156SchemaAndRows(t *testing.T) {
	ctx := t.Context()
	oracle := openUnmigratedSQLiteStore(t, filepath.Join(t.TempDir(), "real-v156.db"))
	if err := applyMigrationPrefixForTest(ctx, oracle, migrationPlan(), 156); err != nil {
		t.Fatal(err)
	}
	state := openHistoricalTestDatabase(t, filepath.Join(t.TempDir(), "seed-v156.db"), 177)

	defer state.Close()
	_, run, err := newMigrationFixtureRunService(t, state).Create(ctx, application.CreateRunRequest{
		Goal: "preserve fixture rows", Profile: "code", WorkspaceID: "ws-structured",
		Budget: domain.Budget{MaxTurns: 5, MaxToolCalls: 20},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newMigrationFixtureRunService(t, state).Start(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	turn, err := state.BeginSupervisorTurn(ctx, acquireTestRunExecutionLease(t, ctx, state, run.ID), "historical input")
	if err != nil {
		t.Fatal(err)
	}
	payload, err := toolgateway.NormalizeStructuredMemoryPayload(toolgateway.NoteCreateTool,
		json.RawMessage(`{"title":"v156","content":"preserve row and actor"}`))
	if err != nil {
		t.Fatal(err)
	}
	operation := runmutation.SupervisorToolOperationKey(run.ID, turn.Checkpoint.NextTurn, string(toolgateway.NoteCreateTool), string(payload))
	callID, err := runmutation.SupervisorToolCallID(operation, 1)
	if err != nil {
		t.Fatal(err)
	}
	attempt := llm.ModelAttempt{Number: 1, TransportAttempt: 1, MaxAttempts: 1, Provider: "test", Model: "model"}
	if inserted, err := state.RecordSupervisorModelStarted(ctx, turn.Checkpoint, attempt); err != nil || !inserted {
		t.Fatalf("record model start: %t %v", inserted, err)
	}
	attempt.Outcome = llm.OutcomeSuccess
	if _, err := state.RecordSupervisorModelCompleted(ctx, turn.Checkpoint, attempt,
		llm.ChatResponse{Provider: "test", Model: "model", Usage: llm.Usage{InputTokens: 1, OutputTokens: 1, TotalTokens: 2},
			ToolCalls: []llm.ToolCall{{ID: callID, Name: string(toolgateway.NoteCreateTool), Arguments: payload}}}); err != nil {
		t.Fatal(err)
	}
	job := commandRuntimeMigrationJob(t, state, domain.RunExecutionPermissionFullAccess,
		commandruntimeadapter.HostUnsandboxed(strings.Repeat("a", 64)))
	insertV162CommandRuntimeJob(t, state, job)
	for _, statement := range []string{
		`UPDATE run_supervisor_tool_calls SET rowid=23;`,
		`UPDATE command_runtime_jobs SET rowid=47,version=version+1,state='running',pid=123,process_group=123,job_assigned_at_creation=1,started_at=created_at;`,
	} {
		if _, err := state.db.ExecContext(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := state.db.ExecContext(ctx, `INSERT INTO web_evidence_operations
		(rowid,key_digest,protocol_version,request_fingerprint,run_id,tool_name,response_json,created_at)
		VALUES (71,?,'web_evidence_operation.v1',?,?,'web_search','{}','2026-09-21T00:00:00Z')`,
		strings.Repeat("b", 64), strings.Repeat("c", 64), run.ID); err != nil {
		t.Fatal(err)
	}
	tables := []string{"run_supervisor_tool_calls", "run_supervisor_tool_call_agents", "command_runtime_jobs", "command_runtime_job_agents", "web_evidence_operations"}
	before := map[string][][]any{}
	donorBefore := map[string][][]any{}
	for _, table := range tables {
		before[table] = legacyFixtureRows(t, state, table)
		donorBefore[table] = append([][]any(nil), before[table]...)
		if len(before[table]) != 1 {
			t.Fatalf("%s fixture is not populated: %d", table, len(before[table]))
		}
	}
	// Only v163's trailing empty grant pair is absent from the old job schema.
	before["command_runtime_jobs"][0] = before["command_runtime_jobs"][0][:len(before["command_runtime_jobs"][0])-2]
	ledgerBefore, err := state.loadAppliedMigrations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	donor := state
	donorSchema := legacyFixtureSchema(t, donor)
	state = historicalTestDatabaseFromSeed(t, donor, filepath.Join(t.TempDir(), "real-seeded-v156.db"), 156)
	if !reflect.DeepEqual(legacyFixtureSchema(t, donor), donorSchema) {
		t.Fatal("historical import changed donor schema")
	}
	if after, err := donor.loadAppliedMigrations(ctx); err != nil || !reflect.DeepEqual(after, ledgerBefore) {
		t.Fatalf("historical import changed donor migration ledger: %v", err)
	}
	for _, table := range tables {
		if !reflect.DeepEqual(legacyFixtureRows(t, donor, table), donorBefore[table]) {
			t.Fatalf("historical import changed donor %s", table)
		}
	}
	wantSchema, gotSchema := legacyFixtureSchema(t, oracle), legacyFixtureSchema(t, state)
	for key, want := range wantSchema {
		if got := gotSchema[key]; got != want {
			t.Errorf("v156 schema %s:\n got: %s\nwant: %s", key, got, want)
		}
	}
	for key := range gotSchema {
		if _, exists := wantSchema[key]; !exists {
			t.Errorf("unexpected v156 schema object %s", key)
		}
	}
	ledgerAfter, err := state.loadAppliedMigrations(ctx)
	if err != nil || len(ledgerAfter) != 156 {
		t.Fatalf("v156 migration prefix: count=%d err=%v", len(ledgerAfter), err)
	}
	if err := validateMigrationPlan(migrationPlan(), ledgerAfter); err != nil {
		t.Fatal(err)
	}
	for version, value := range ledgerAfter {
		if !reflect.DeepEqual(value, ledgerBefore[version]) {
			t.Fatalf("migration %d was rewritten", version)
		}
	}
	for _, table := range tables {
		if after := legacyFixtureRows(t, state, table); !reflect.DeepEqual(after, before[table]) {
			t.Errorf("%s data or rowid changed:\n got: %#v\nwant: %#v", table, after, before[table])
		}
	}
	for pragma, want := range map[string]int{"foreign_keys": 1, "legacy_alter_table": 0} {
		var got int
		if err := state.db.QueryRowContext(ctx, "PRAGMA "+pragma).Scan(&got); err != nil || got != want {
			t.Errorf("restored %s=%d want=%d err=%v", pragma, got, want, err)
		}
	}
	assertNoForeignKeyViolations(t, state.db)
}

func TestHistoricalFixtureImportRollsBackRowsSchemaAndLedger(t *testing.T) {
	ctx := t.Context()
	donor := openHistoricalTestDatabase(t, filepath.Join(t.TempDir(), "seed.db"), 177)
	for range 2 {
		if err := donor.SaveSession(ctx, session.New("", "same title", "code")); err != nil {
			t.Fatal(err)
		}
	}
	target := openHistoricalTestDatabase(t, filepath.Join(t.TempDir(), "target.db"), 156)
	if err := target.SaveSession(ctx, session.New("", "preserve target", "code")); err != nil {
		t.Fatal(err)
	}
	// Fail after the import has deleted destination data and copied one Session,
	// proving that row insertion and trigger suspension share one transaction.
	if _, err := target.db.ExecContext(ctx, `CREATE UNIQUE INDEX fixture_session_title ON sessions(title)`); err != nil {
		t.Fatal(err)
	}
	beforeSchema := legacyFixtureSchema(t, target)
	beforeRows := runSeedBoundaryRows(t, target)
	beforeSessions := legacyFixtureRows(t, target, "sessions")
	donorSessions := legacyFixtureRows(t, donor, "sessions")
	beforeLedger, err := target.loadAppliedMigrations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := copyHistoricalFixtureData(ctx, donor, target); err == nil || !strings.Contains(err.Error(), "UNIQUE constraint failed") {
		t.Fatalf("historical import did not exercise its late insertion failure: %v", err)
	}
	if !reflect.DeepEqual(legacyFixtureSchema(t, target), beforeSchema) ||
		!reflect.DeepEqual(runSeedBoundaryRows(t, target), beforeRows) ||
		!reflect.DeepEqual(legacyFixtureRows(t, target, "sessions"), beforeSessions) {
		t.Fatal("failed historical import changed destination rows or schema")
	}
	if after, err := target.loadAppliedMigrations(ctx); err != nil || !reflect.DeepEqual(after, beforeLedger) {
		t.Fatalf("failed historical import changed migration ledger: %v", err)
	}
	if !reflect.DeepEqual(legacyFixtureRows(t, donor, "sessions"), donorSessions) {
		t.Fatal("failed historical import changed donor rows")
	}
	assertNoForeignKeyViolations(t, target.db)
}

func TestLegacyFixtureRejectsModernQueueRevisionWithoutDiscardingHistory(t *testing.T) {
	state, err := Open(filepath.Join(t.TempDir(), "modern-queue.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer state.Close()
	ctx := t.Context()
	_, created := createWorkItemTestRun(t, ctx, state, "preserve modern queue revision")
	run, err := application.NewRunService(state).Start(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	queued, err := state.EnqueueOperatorSteering(ctx, domain.EnqueueOperatorSteeringRequest{
		RunID: run.ID, SessionID: run.SessionID, Content: "original content",
		OperationKey: "legacy-guard-queue-0001", RequestedBy: "operator"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = state.ReviseOperatorSteering(ctx, domain.ReviseOperatorSteeringRequest{
		SessionID: run.SessionID, MessageID: queued.Message.ID, ExpectedRevision: 0,
		Content: "revised content", OperationKey: "legacy-guard-revision-0001", RequestedBy: "operator"})
	if err != nil {
		t.Fatal(err)
	}
	before, err := state.loadAppliedMigrations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	target := openHistoricalTestDatabase(t, filepath.Join(t.TempDir(), "rejected-import.db"), 156)
	targetSchema := legacyFixtureSchema(t, target)
	targetRows := runSeedBoundaryRows(t, target)
	if err := copyHistoricalFixtureData(ctx, state, target); err == nil || !strings.Contains(err.Error(), "operator_steering_revisions") {
		t.Fatalf("historical import did not reject incompatible operator_steering_revisions: %v", err)
	}
	if !reflect.DeepEqual(legacyFixtureSchema(t, target), targetSchema) || !reflect.DeepEqual(runSeedBoundaryRows(t, target), targetRows) {
		t.Fatal("rejected import changed the historical destination")
	}
	var count, revision int
	var content string
	if err := state.db.QueryRowContext(ctx, `SELECT count(*) FROM operator_steering_revisions`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("revision receipt was discarded: count=%d err=%v", count, err)
	}
	if err := state.db.QueryRowContext(ctx, `SELECT revision,content FROM operator_steering_messages WHERE id=?`, queued.Message.ID).Scan(&revision, &content); err != nil || revision != 1 || content != "revised content" {
		t.Fatalf("revised message changed: revision=%d content=%q err=%v", revision, content, err)
	}
	after, err := state.loadAppliedMigrations(ctx)
	if err != nil || !reflect.DeepEqual(before, after) {
		t.Fatalf("rejected import changed migration ledger: %v", err)
	}
}
