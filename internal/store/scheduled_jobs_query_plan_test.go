package store

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Check the complete production queries, including consent joins; a
// millisecond-rounded or unindexed time key must not silently bring back a
// temporary sort of the entire ready queue for each LIMIT 1 selection.
func TestScheduledJobExactTimeQueryPlans(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "schedule-plans.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	when := ts(time.Now())
	for _, scope := range []int{0, 1, 2} {
		for _, tc := range []struct {
			sql, idx string
			args     []any
		}{
			{scheduledClaimSQL(scope), "idx_scheduled_jobs_exact_wake", []any{when}},
			{scheduledReconcileSQL(scope), "idx_scheduled_jobs_exact_expiry", []any{when, 3}},
		} {
			rows, err := st.db.Query("EXPLAIN QUERY PLAN "+tc.sql, tc.args...)
			if err != nil {
				t.Fatal(err)
			}
			var details string
			for rows.Next() {
				var id, parent, unused int
				var detail string
				if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
					t.Fatal(err)
				}
				details += detail + "\n"
			}
			if err := rows.Err(); err != nil {
				t.Fatal(err)
			}
			if err := rows.Close(); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(details, tc.idx+" (status=? AND <expr><?)") || strings.Contains(details, "USE TEMP B-TREE") {
				t.Fatalf("scope=%d did not seek/sort in %s: %s", scope, tc.idx, details)
			}
		}
	}
}
