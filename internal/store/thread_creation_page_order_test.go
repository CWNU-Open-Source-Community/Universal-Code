package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

// seedCreationPageThreads creates Threads through the normal Run service path at
// the given offsets inside one shared second and returns their ids oldest first.
func seedCreationPageThreads(t testing.TB, st *SQLiteStore, offsets []time.Duration) []string {
	t.Helper()
	base := time.Date(2026, time.August, 12, 10, 0, 0, 500000000, time.UTC)
	seed := &threadSearchCreationStore{SQLiteStore: st, createdAt: base}
	runs := application.NewRunService(seed)
	ids := make([]string, 0, len(offsets))
	for index, offset := range offsets {
		seed.createdAt = base.Add(offset)
		_, run, err := runs.Create(t.Context(), application.CreateRunRequest{
			Goal: fmt.Sprintf("thread creation order %03d", index), Profile: "review", ModelRoute: "review"})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, domain.InitialThreadID(run.ID))
	}
	return ids
}

func BenchmarkSQLiteThreadCreationPage(b *testing.B) {
	st := openCurrentTestDatabase(b, filepath.Join(b.TempDir(), "threads.db"))
	offsets := make([]time.Duration, 256)
	for i := range offsets {
		offsets[i] = time.Duration(i) * time.Millisecond
	}
	seedCreationPageThreads(b, st, offsets)
	for _, limit := range []int{1, 20, maxStoreReadPageLimit} {
		b.Run(fmt.Sprintf("limit=%d", limit), func(b *testing.B) {
			filter := domain.ThreadFilter{Limit: limit}
			b.ReportAllocs()
			for b.Loop() {
				items, err := st.ListThreadsByCreationPage(b.Context(), filter, time.Time{}, "")
				if err != nil || len(items) != limit {
					b.Fatalf("listed %d threads, want %d: %v", len(items), limit, err)
				}
			}
		})
	}
}

func listedThreadOrder(t *testing.T, st *SQLiteStore, ids []string,
	anchor time.Time, anchorID string, limit int,
) []string {
	t.Helper()
	items, err := st.ListThreadsByCreationPage(t.Context(), domain.ThreadFilter{Limit: limit}, anchor, anchorID)
	if err != nil {
		t.Fatal(err)
	}
	got := make([]string, 0, len(items))
	for _, item := range items {
		if slices.Contains(ids, item.ID) {
			got = append(got, item.ID)
		}
	}
	return got
}

// GET /api/v1/threads promises created_at DESC, id DESC. ts() trims trailing
// fractional zeros, so raw RFC3339Nano text puts "...00.5Z" (500ms) above
// "...00.52Z" (520ms); only read_pages.go's padded UTC key orders them, which is
// why the runs, sessions, scheduled jobs and saved-message lists already use it.
func TestSQLiteThreadCreationPageOrdersMillisecondCreationTimeNewestFirst(t *testing.T) {
	st := openWorkItemTestStore(t)
	ids := seedCreationPageThreads(t, st, []time.Duration{0, 20 * time.Millisecond, 40 * time.Millisecond})
	if got, want := listedThreadOrder(t, st, ids, time.Time{}, "", 100), []string{ids[2], ids[1], ids[0]}; !slices.Equal(got, want) {
		t.Fatalf("newest-first Thread creation page misordered same-second stamps: got=%v want=%v", got, want)
	}
}

func TestSQLiteThreadCreationPageOrdersSubMillisecondCreationTimeNewestFirst(t *testing.T) {
	st := openWorkItemTestStore(t)
	ids := seedCreationPageThreads(t, st, []time.Duration{0, 100 * time.Nanosecond, 200 * time.Nanosecond})
	if got, want := listedThreadOrder(t, st, ids, time.Time{}, "", 100), []string{ids[2], ids[1], ids[0]}; !slices.Equal(got, want) {
		t.Fatalf("newest-first Thread creation page misordered sub-millisecond stamps: got=%v want=%v", got, want)
	}
}

// The cursor anchor is re-formatted rather than read back, so the same raw text
// key also breaks the continuation: a page size of 2 must not return the oldest
// Thread first or reveal the newest Thread only on a later page.
func TestSQLiteThreadCreationPageCursorWalkKeepsNewestFirstOrder(t *testing.T) {
	st := openWorkItemTestStore(t)
	ctx := t.Context()
	ids := seedCreationPageThreads(t, st, []time.Duration{0, 20 * time.Millisecond, 40 * time.Millisecond})

	var combined []string
	anchor := time.Time{}
	anchorID := ""
	for range 4 {
		items, err := st.ListThreadsByCreationPage(ctx, domain.ThreadFilter{Limit: 2}, anchor, anchorID)
		if err != nil {
			t.Fatal(err)
		}
		if len(items) == 0 {
			break
		}
		for _, item := range items {
			if slices.Contains(ids, item.ID) {
				combined = append(combined, item.ID)
			}
		}
		anchor, anchorID = items[len(items)-1].CreatedAt, items[len(items)-1].ID
	}
	if want := []string{ids[2], ids[1], ids[0]}; !slices.Equal(combined, want) {
		t.Fatalf("cursor-walked Thread pages differ from the newest-first order: got=%v want=%v", combined, want)
	}
}

func TestSQLiteThreadCreationPageReadsAssignmentsWithLookahead(t *testing.T) {
	st := openWorkItemTestStore(t)
	ctx := t.Context()
	ids := seedCreationPageThreads(t, st, make([]time.Duration, maxStoreReadPageLimit+1))
	slices.Sort(ids)
	slices.Reverse(ids)
	if _, err := st.PinThread(ctx, ids[0], true); err != nil {
		t.Fatal(err)
	}
	lookahead := ids[maxStoreReadPageLimit-1]
	if _, err := st.db.ExecContext(ctx, `UPDATE thread_project_assignments
		SET project_workspace_id='moved', version=3 WHERE thread_id=?`, lookahead); err != nil {
		t.Fatal(err)
	}

	// With no idle connections, each independent database read returns a
	// connection to the pool and closes it. The page should need just one.
	st.db.SetMaxIdleConns(0)
	before := st.db.Stats().MaxIdleClosed
	filter := domain.ThreadFilter{Limit: maxStoreReadPageLimit}
	items, err := st.ListThreadsByCreationPage(ctx, filter, time.Time{}, "")
	reads := st.db.Stats().MaxIdleClosed - before
	st.db.SetMaxIdleConns(1)
	if err != nil || len(items) != filter.Limit {
		t.Fatalf("page length=%d err=%v", len(items), err)
	}
	if reads != 1 {
		t.Errorf("page used %d database reads, want 1", reads)
	}
	for i, item := range items {
		if item.ID != ids[i] || item.Pinned != (i == 0) {
			t.Fatalf("unexpected thread at %d: %+v", i, item)
		}
	}
	last := items[len(items)-1]
	if last.ProjectWorkspaceID != "moved" || last.ProjectAssignmentVersion != 3 {
		t.Fatalf("missing lookahead assignment: %+v", last)
	}
	// The client continues after the last visible item, before the lookahead.
	anchor := items[len(items)-2]
	next, err := st.ListThreadsByCreationPage(ctx, filter, anchor.CreatedAt, anchor.ID)
	if err != nil || len(next) != 2 || next[0] != last || next[1].ID != ids[len(ids)-1] {
		t.Fatalf("continuation=%+v err=%v", next, err)
	}
}

func TestSQLiteThreadCreationPageMissingAssignmentAndCancellation(t *testing.T) {
	st := openWorkItemTestStore(t)
	ctx := t.Context()
	ids := seedCreationPageThreads(t, st, []time.Duration{0, time.Second})
	if _, err := st.db.ExecContext(ctx, `DELETE FROM thread_project_assignments WHERE thread_id=?`, ids[0]); err != nil {
		t.Fatal(err)
	}
	items, err := st.ListThreadsByCreationPage(ctx, domain.ThreadFilter{Limit: 1}, time.Time{}, "")
	if err != nil || len(items) != 1 || items[0].ID != ids[1] {
		t.Fatalf("off-page missing assignment: items=%+v err=%v", items, err)
	}
	items, err = st.ListThreadsByCreationPage(ctx, domain.ThreadFilter{Limit: 2}, time.Time{}, "")
	if !errors.Is(err, sql.ErrNoRows) || items != nil {
		t.Fatalf("page with missing assignment: items=%+v err=%v", items, err)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	items, err = st.ListThreadsByCreationPage(canceled, domain.ThreadFilter{Limit: 1}, time.Time{}, "")
	if !errors.Is(err, context.Canceled) || items != nil {
		t.Fatalf("canceled page: items=%+v err=%v", items, err)
	}
}

func TestSQLiteThreadCreationPageHistoricalAssignments(t *testing.T) {
	for _, version := range []int{215, 217} {
		t.Run(fmt.Sprintf("v%d", version), func(t *testing.T) {
			ctx := t.Context()
			st := openHistoricalTestDatabase(t, filepath.Join(t.TempDir(), "threads.db"), version)
			ws := WorkspaceRecord{ID: "execution", Name: "workspace", RootPath: t.TempDir()}
			if err := st.SaveWorkspace(ctx, ws); err != nil {
				t.Fatal(err)
			}
			_, run, err := newMigrationFixtureRunService(t, st).Create(ctx, application.CreateRunRequest{
				Goal: "historical thread", Profile: "review", WorkspaceID: ws.ID})
			if err != nil {
				t.Fatal(err)
			}
			id := domain.InitialThreadID(run.ID)
			if version == 217 {
				if _, err := st.db.ExecContext(ctx, `UPDATE thread_project_assignments
					SET project_workspace_id='', version=2 WHERE thread_id=?`, id); err != nil {
					t.Fatal(err)
				}
			}
			want, err := st.GetThread(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			items, err := st.ListThreadsByCreationPage(ctx, domain.ThreadFilter{Limit: 1}, time.Time{}, "")
			if err != nil || len(items) != 1 || items[0] != want {
				t.Fatalf("historical page=%+v want=%+v err=%v", items, want, err)
			}
		})
	}
}

func TestSQLiteThreadCreationPageUsesAssignmentIndex(t *testing.T) {
	st := openWorkItemTestStore(t)
	query := threadCreationPageSQL("WHERE status = ? AND pinned = ?", "threads.pinned")
	rows, err := st.db.QueryContext(t.Context(), "EXPLAIN QUERY PLAN "+query,
		domain.ThreadActive, true, maxStoreReadPageLimit)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var plan string
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err := rows.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		plan += detail + "\n"
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(plan, "idx_threads_status_pinned_created (status=? AND pinned=?)") ||
		!strings.Contains(plan, "SEARCH p USING ") || !strings.Contains(plan, "(thread_id=?) LEFT-JOIN") {
		t.Fatalf("expected indexed creation page and assignment lookups:\n%s", plan)
	}
}
