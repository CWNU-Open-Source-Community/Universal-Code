package store

import (
	"path/filepath"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

// Install over a real v244 history, including a legacy start whose payload
// cannot be parsed. An indexing migration must not reject or rewrite it.
func TestV245IndexesUpgradeWithoutRewritingHistory(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "upgrade.db")
	old := openHistoricalTestDatabase(t, path, 244)
	_, run, err := application.NewRunService(old).Create(ctx, application.CreateRunRequest{
		Goal: "indexed historical message", Profile: "review", Interactive: true, Budget: domain.Budget{MaxTurns: 8}})
	if err != nil {
		t.Fatal(err)
	}
	id := branchReplyEvent(t, old, run, "historical record")
	if _, err := old.db.Exec(`UPDATE run_events SET type='model.started',source='model_gateway',payload_json='old non-JSON' WHERE event_id=?`, id); err != nil {
		t.Fatal(err)
	}
	before, err := old.loadAppliedMigrations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	now, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer now.Close()
	after, err := now.loadAppliedMigrations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for v, row := range before {
		if after[v] != row {
			t.Fatalf("changed v%d: %+v -> %+v", v, row, after[v])
		}
	}
	if _, ok := after[245]; !ok {
		t.Fatal("upgrade did not add v245")
	}
	var raw string
	if err := now.db.QueryRow(`SELECT payload_json FROM run_events WHERE event_id=?`, id).Scan(&raw); err != nil || raw != "old non-JSON" {
		t.Fatalf("changed stored payload: %q %v", raw, err)
	}
	for _, idx := range []string{"idx_run_events_primary_model_start", "idx_scheduled_jobs_exact_wake", "idx_scheduled_jobs_exact_expiry"} {
		var count int
		if err := now.db.QueryRow(`SELECT count(*) FROM sqlite_schema WHERE type='index' AND name=?`, idx).Scan(&count); err != nil || count != 1 {
			t.Fatalf("missing %s: %v", idx, err)
		}
	}
}
