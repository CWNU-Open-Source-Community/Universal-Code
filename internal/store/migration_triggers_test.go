package store

import (
	"path/filepath"
	"testing"
)

func TestLiveMigrationTriggersRespectTableRebuilds(t *testing.T) {
	const moved = "CREATE TRIGGER IF NOT EXISTS moved AFTER UPDATE ON kept BEGIN SELECT 1; END"
	const references = " CREATE TRIGGER watch AFTER INSERT ON kept BEGIN SELECT id FROM rebuilt; END"
	const fresh = "create trigger fresh AFTER INSERT ON rebuilt BEGIN SELECT 2; END"
	triggers := liveMigrationTriggers([]migration{
		{Statements: []string{
			"CREATE TRIGGER moved AFTER UPDATE ON rebuilt BEGIN SELECT 1; END",
			"CREATE TRIGGER retired BEFORE DELETE ON rebuilt BEGIN SELECT 1; END",
			"CREATE TRIGGER temporary AFTER INSERT ON kept BEGIN SELECT 1; END",
			references,
		}},
		{Statements: []string{
			"DROP TRIGGER IF EXISTS moved", moved,
			"DROP TRIGGER temporary",
			"DROP TABLE IF EXISTS rebuilt",
			"CREATE TABLE rebuilt (id INTEGER PRIMARY KEY)",
			fresh,
		}},
	})
	if len(triggers) != 3 || triggers["moved"].statement != moved ||
		triggers["watch"].statement != references || triggers["fresh"].statement != fresh {
		t.Fatalf("unexpected live triggers: %+v", triggers)
	}
}

func BenchmarkReopenLocalSQLiteStore(b *testing.B) {
	path := filepath.Join(b.TempDir(), "test.db")
	db, err := Open(path)
	if err != nil {
		b.Fatal(err)
	}
	if err := db.Close(); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	for b.Loop() {
		st, err := Open(path)
		if err != nil {
			b.Fatal(err)
		}
		if err := st.Close(); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkBuildAllMigrations(b *testing.B) {
	b.ReportAllocs()
	for b.Loop() {
		if n := len(migrationPlan()); n != LatestSchemaVersion {
			b.Fatal(n)
		}
	}
}
