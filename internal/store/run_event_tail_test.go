package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
)

// The tail is a sequence in one Run's ledger, not its row count, insertion
// order, global maximum, or a synthetic zero for an unknown Run.
func TestRunEventTailLedgerBoundaries(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "event-tail.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := t.Context()
	if _, err := st.db.ExecContext(ctx, `
		INSERT INTO missions(id, goal, profile, scope_json, created_at, updated_at)
		VALUES ('m', 'fixture', 'code', '{}', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z');
		INSERT INTO runs(id, mission_id, status, config_json, budget_json, created_at, updated_at)
		VALUES ('a', 'm', 'created', '{}', '{}', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z'),
		('b', 'm', 'created', '{}', '{}', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z'),
		('empty', 'm', 'created', '{}', '{}', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z');
		INSERT INTO run_events(event_id, version, run_id, mission_id, sequence, type, source, subject_id, payload_json, created_at)
		VALUES ('a-19', 'v1', 'a', 'm', 19, 'fixture', 'test', '', '{}', '2026-01-01T00:00:00Z'),
		('a-2', 'v1', 'a', 'm', 2, 'fixture', 'test', '', '{}', '2026-01-01T00:00:00Z'),
		('b-19', 'v1', 'b', 'm', 19, 'fixture', 'test', '', '{}', '2026-01-01T00:00:00Z'),
		('b-5000', 'v1', 'b', 'm', 5000, 'fixture', 'test', '', '{}', '2026-01-01T00:00:00Z');`); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]int64{" a ": 19, "b": 5000, "empty": 0} {
		got, err := st.LatestRunEventSequence(ctx, id)
		if err != nil || got != want {
			t.Fatalf("tail(%q) = %d, %v; want %d", id, got, err, want)
		}
	}
	if _, err := st.LatestRunEventSequence(ctx, "missing"); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("tail(missing) error = %v; want sql.ErrNoRows", err)
	}
	page, err := st.ListRunEventsAfterSequence(ctx, "a", 2, 2)
	if err != nil || len(page) != 1 || page[0].Sequence != 19 {
		t.Fatalf("page after gap = %#v, %v", page, err)
	}
}
