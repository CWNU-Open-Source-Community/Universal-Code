package store

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"
)

func (s *SQLiteStore) testFullExportMessageCount(ctx context.Context, threadID string) (int, error) {
	var total int
	err := s.db.QueryRowContext(ctx, `SELECT
		(SELECT COUNT(*) FROM thread_runs binding JOIN session_messages message
			ON message.session_id = binding.session_id WHERE binding.thread_id = ?)
		+ (SELECT COUNT(*) FROM thread_runs binding JOIN operator_steering_messages steering
			ON steering.run_id = binding.run_id AND steering.session_id = binding.session_id
			WHERE binding.thread_id = ? AND steering.status IN ('pending', 'cancelled'))`,
		strings.TrimSpace(threadID), strings.TrimSpace(threadID)).Scan(&total)
	return total, err
}

func TestThreadExportMessageThresholdMatchesFullCount(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE thread_runs(thread_id text, run_id text, session_id text, ordinal integer);
 CREATE TABLE session_messages(id integer primary key, session_id text, compacted integer);
 CREATE TABLE operator_steering_messages(run_id text, session_id text, status text);
 INSERT INTO thread_runs VALUES('a','r1','s1',1),('a','r2','s2',2),('b','r3','s3',1);
 WITH RECURSIVE x(v) AS (VALUES(1) UNION ALL SELECT v+1 FROM x WHERE v<998) INSERT INTO session_messages SELECT v, CASE v % 2 WHEN 0 THEN 's1' ELSE 's2' END,v%3=1 FROM x;
 INSERT INTO session_messages(session_id,compacted) VALUES('s3',0);
 INSERT INTO operator_steering_messages VALUES ('r2','s2','pending'),('r1','s1','cancelled'),('r1','s1','committed'),('r2','s1','pending'),('r3','s3','pending');`)
	if err != nil {
		t.Fatal(err)
	}
	s := &SQLiteStore{db: db}
	for _, th := range []string{"a", " b ", "missing"} {
		total, err := s.testFullExportMessageCount(t.Context(), th)
		if err != nil {
			t.Fatal(err)
		}
		for shown := 0; shown <= maxThreadExportSection; shown++ {
			b, e := s.threadExportMessagesBeyond(t.Context(), th, shown)
			if e != nil || b != (total > shown) {
				t.Fatalf("%q shown %d total %d => %v %v", th, shown, total, b, e)
			}
		}
	}
	if _, err := db.Exec("INSERT INTO operator_steering_messages VALUES('r1','s1','pending')"); err != nil {
		t.Fatal(err)
	}
	yes, err := s.threadExportMessagesBeyond(t.Context(), "a", 1000)
	if err != nil || !yes {
		t.Fatalf("crossed exact boundary: %t %v", yes, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.threadExportMessagesBeyond(ctx, "a", 0); err == nil {
		t.Fatal("missing cancellation")
	}
}

func TestThreadExportAuditObservationSaturatesAtOneExtraRow(t *testing.T) {
	db, err := sql.Open("sqlite3", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	db.SetMaxOpenConns(1)
	_, err = db.Exec(`CREATE TABLE thread_runs(thread_id TEXT, run_id TEXT, ordinal INTEGER);
		CREATE TABLE run_events(event_id TEXT, version TEXT, run_id TEXT, mission_id TEXT,
			sequence INTEGER, type TEXT, source TEXT, subject_id TEXT, payload_json TEXT, created_at TEXT);
		CREATE INDEX idx_run_events_run_sequence ON run_events(run_id, sequence);
		INSERT INTO thread_runs VALUES('target','z-first',1),('target','a-second',2),('unrelated','other',1);
		INSERT INTO run_events VALUES('other','v1','other','mission',1,'fixture','test',NULL,'{}','2026-01-01T00:00:00Z');`)
	if err != nil {
		t.Fatal(err)
	}
	s := &SQLiteStore{db: db}
	var previous int
	for _, n := range []int{0, 999, 1000, 1001, 2500} {
		if n > previous {
			_, err = db.Exec(`WITH RECURSIVE numbered(n) AS (VALUES(?) UNION ALL SELECT n+1 FROM numbered WHERE n<?)
				INSERT INTO run_events SELECT printf('event-%04d',n),'v1',
					CASE n%2 WHEN 1 THEN 'z-first' ELSE 'a-second' END,
					'mission',n,'fixture','test',NULL,'{}','2026-01-01T00:00:00Z' FROM numbered`, previous+1, n)
			if err != nil {
				t.Fatal(err)
			}
			previous = n
		}
		page, observed, err := s.listThreadExportAuditEvents(t.Context(), " target ")
		if err != nil {
			t.Fatal(err)
		}
		if observed != min(n, maxThreadExportSection+1) ||
			len(page) != min(n, maxThreadExportSection) || (observed > len(page)) != (n > len(page)) {
			t.Fatalf("n=%d page=%d observed=%d", n, len(page), observed)
		}
		for i, event := range page {
			want := 2*i + 1
			if i >= (n+1)/2 {
				want = 2 * (i - (n+1)/2 + 1)
			}
			if event.Sequence != int64(want) || event.EventID != fmt.Sprintf("event-%04d", want) {
				t.Fatalf("n=%d i=%d event=%+v, want sequence %d", n, i, event, want)
			}
		}
	}
}
