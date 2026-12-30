package store

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestV246RunWakeIndexPreservesHistoryAndBoundsSelection(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "wake-upgrade.db")
	old := openHistoricalTestDatabase(t, path, 245)
	run := createEligibleRunWakeTestRun(t, ctx, old)
	instant := time.Date(2026, 9, 29, 12, 0, 0, 101, time.UTC)
	intent, op := newRunWakeTestSchedule(run, instant, 3)
	if _, _, _, err := old.CreateRunWakeIntent(ctx, intent, op); err != nil {
		t.Fatal(err)
	}
	readRaw := func(s *SQLiteStore) [3]string {
		t.Helper()
		var v [3]string
		if err := s.db.QueryRowContext(ctx, "SELECT created_at,next_wake_at,deadline_at FROM run_wake_intents WHERE id=?", intent.ID).Scan(&v[0], &v[1], &v[2]); err != nil {
			t.Fatal(err)
		}
		return v
	}
	raw := readRaw(old)
	before, err := old.loadAppliedMigrations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	after, err := st.loadAppliedMigrations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for version, row := range before {
		if after[version] != row {
			t.Fatalf("migration %d changed", version)
		}
	}
	if _, ok := after[246]; !ok {
		t.Fatal("missing v246 migration")
	}
	if got := readRaw(st); got != raw {
		t.Fatalf("migration rewrote timestamps: before=%v after=%v", raw, got)
	}
	receipt, ok, err := st.GetRunWakeOperation(ctx, op.KeyDigest)
	if err != nil || !ok || receipt.IntentID != intent.ID || receipt.RequestFingerprint != op.RequestFingerprint {
		t.Fatalf("lost original operation identity: receipt=%+v found=%t err=%v", receipt, ok, err)
	}
	rows, err := st.db.QueryContext(ctx, "EXPLAIN QUERY PLAN "+runWakeDueQuery, ts(intent.NextWakeAt), 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var details strings.Builder
	for rows.Next() {
		var a, b, c int
		var detail string
		if err := rows.Scan(&a, &b, &c, &detail); err != nil {
			t.Fatal(err)
		}
		details.WriteString(detail)
		details.WriteByte('\n')
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	plan := details.String()
	if !strings.Contains(plan, "idx_run_wake_intents_exact_due") || strings.Contains(plan, "TEMP B-TREE") {
		t.Fatalf("exact queue requires an ordered index, not a sort of all candidates:\n%s", plan)
	}
}
