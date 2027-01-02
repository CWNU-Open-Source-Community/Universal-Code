package store

import (
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

func TestProviderReplaySchemaV170AddsPrivateLedgersWithoutChangingExistingRows(t *testing.T) {
	ctx := t.Context()
	st := openUnmigratedSQLiteStore(t, filepath.Join(t.TempDir(), "v169.seed.db"))
	defer st.Close()
	// Current writers need v171 steering columns; import their old public tool
	// history into an independently created real v169 prefix.
	if err := applyMigrationPrefixForTest(ctx, st, migrationPlan(), 172); err != nil {
		t.Fatal(err)
	}
	// Build both real v169 schemas before starting the leased turn. Neither
	// migration prefix depends on the donor's rows.
	target := openHistoricalTestDatabase(t, filepath.Join(t.TempDir(), "v169.db"), 169)
	oracle := openUnmigratedSQLiteStore(t, filepath.Join(t.TempDir(), "v169-oracle.db"))
	defer oracle.Close()
	if err := applyMigrationPrefixForTest(ctx, oracle, migrationPlan(), 169); err != nil {
		t.Fatal(err)
	}
	f := providerReplayFixtureAtStore(t, st)
	f.start(t)
	f.attempt.Outcome = llm.OutcomeSuccess
	if _, err := st.RecordSupervisorModelCompleted(ctx, f.turn.Checkpoint, f.attempt, f.response); err != nil {
		t.Fatal(err)
	}
	callID := f.response.ToolCalls[0].ID
	if _, err := st.RecordSupervisorToolExecutionStarted(ctx, f.turn.Checkpoint, callID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := st.RecordSupervisorToolResult(ctx, f.turn.Checkpoint, domain.SupervisorToolResult{CallID: callID, Status: domain.SupervisorToolCompleted, ResultJSON: `{"ok":true}`, CompletedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := copyHistoricalFixtureData(ctx, st, target); err != nil {
		t.Fatalf("import v169 fixture: %v", err)
	}
	st = target
	if version, err := st.SchemaVersion(ctx); err != nil || version != 169 {
		t.Fatalf("restored schema version=%d want=169 err=%v", version, err)
	}
	if got, want := legacyFixtureSchema(t, st), legacyFixtureSchema(t, oracle); !reflect.DeepEqual(got, want) {
		t.Fatal("restored v169 schema differs from the historical migration prefix")
	}
	beforeRows := readV165SupervisorCallRows(t, ctx, st, f.turn.Run.ID)
	rows, err := st.db.QueryContext(ctx, `SELECT name,sql FROM sqlite_schema WHERE name NOT LIKE 'sqlite_%' ORDER BY name`)
	if err != nil {
		t.Fatal(err)
	}
	beforeSchema := map[string]string{}
	for rows.Next() {
		var name, ddl string
		if err := rows.Scan(&name, &ddl); err != nil {
			t.Fatal(err)
		}
		beforeSchema[name] = ddl
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	_ = rows.Close()
	if err := st.applyMigration(ctx, migrationPlan()[169]); err != nil {
		t.Fatal(err)
	}
	if after := readV165SupervisorCallRows(t, ctx, st, f.turn.Run.ID); !reflect.DeepEqual(beforeRows, after) {
		t.Fatal("v170 changed old tool rows")
	}
	for name, before := range beforeSchema {
		var after string
		if err := st.db.QueryRowContext(ctx, `SELECT sql FROM sqlite_schema WHERE name=?`, name).Scan(&after); err != nil || before != after {
			t.Fatalf("v170 changed old schema object %s: %v", name, err)
		}
	}
	loaded, err := st.LoadSupervisorProviderReplay(ctx, f.turn.Checkpoint)
	if err != nil || len(loaded) != 0 {
		t.Fatalf("migration fabricated native replay: %d %v", len(loaded), err)
	}
	assertNoForeignKeyViolations(t, st.db)
	for _, table := range []string{"run_supervisor_provider_replay", "run_supervisor_context_recoveries"} {
		var count int
		if err := st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+table).Scan(&count); err != nil || count != 0 {
			t.Fatalf("nonempty new ledger %s: %d %v", table, count, err)
		}
	}
}
