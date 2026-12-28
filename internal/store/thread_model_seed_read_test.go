package store

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
)

func TestBranchedRepliesDoNotNeedModelHistoryForBodyOrSearch(t *testing.T) {
	ctx := t.Context()
	st, err := Open(filepath.Join(t.TempDir(), "branched-replies.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_, origin, err := application.NewRunService(st).Create(ctx, application.CreateRunRequest{Goal: "copy public replies", Profile: "review", Interactive: true, Budget: domain.Budget{MaxTurns: 8}})
	if err != nil {
		t.Fatal(err)
	}
	const count = 32
	var last string
	wanted := map[string]bool{}
	for i := 0; i < count; i++ {
		text := fmt.Sprintf("archived reply %03d", i)
		wanted[text] = true
		last = branchReplyEvent(t, st, origin, text)
	}
	branch, err := application.NewThreadBranchService(st).Branch(ctx, domain.ThreadBranchRequest{
		Version: domain.ThreadBranchProtocolVersion, ThreadID: domain.InitialThreadID(origin.ID),
		SourceEventID: last, OperationKey: "branch-body-index", RequestedBy: "test_operator",
	})
	if err != nil {
		t.Fatal(err)
	}
	var ordinal, seq int64
	seen := map[string]bool{}
	for {
		page, err := st.ListThreadTranscriptSourceBefore(ctx, branch.Thread.ID, ordinal, seq, 5)
		if err != nil {
			t.Fatal(err)
		}
		if len(page) == 0 {
			break
		}
		for _, row := range page {
			if row.Event == nil || row.Event.Type != events.ModelPublicCommentaryEvent {
				continue
			}
			if row.PageModelStart != nil {
				t.Fatal("copied history invented a model start")
			}
			body, err := st.GetThreadSearchMessage(ctx, branch.Thread.ID, row.Event.EventID)
			if err != nil || !wanted[body.Content] || seen[body.Content] {
				t.Fatalf("missing or duplicated copied body: %+v %v", body, err)
			}
			seen[body.Content] = true
		}
		tail := page[len(page)-1]
		ordinal, seq = tail.Ordinal, tail.Sequence
	}
	if len(seen) != count {
		t.Fatalf("paged %d/%d copied replies", len(seen), count)
	}
	// Put a historically unreadable start immediately before a *new* reply.
	// A transcript that actually displays attribution still reports the error;
	// retrieving or searching the standalone public body must not touch it.
	malformed := branchReplyEvent(t, st, branch.Run, "placeholder event")
	if _, err := st.db.Exec(`UPDATE run_events SET type='model.started',source='model_gateway',payload_json='not json' WHERE event_id=?`, malformed); err != nil {
		t.Fatal(err)
	}
	id := branchReplyEvent(t, st, branch.Run, "searchable standalone reply")
	if _, err := st.ListThreadTranscriptSourceBefore(ctx, branch.Thread.ID, 0, 0, 1); err == nil || !strings.Contains(err.Error(), "malformed JSON") {
		t.Fatalf("fixture did not exercise the failing model seed: %v", err)
	}
	if body, err := st.GetThreadSearchMessage(ctx, branch.Thread.ID, id); err != nil || body.Content != "searchable standalone reply" {
		t.Fatalf("saved body depended on model metadata: %+v %v", body, err)
	}
	matches, err := st.SearchThreadMessages(ctx, "standalone reply", branch.Thread.ID, false, time.Time{}, "", 5)
	if err != nil || len(matches) != 1 || matches[0].MessageID != id {
		t.Fatalf("search depended on model metadata: %+v %v", matches, err)
	}
}

func TestTranscriptModelStartUsesSparseIndex(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "model-index.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	plan, err := st.db.Query("EXPLAIN QUERY PLAN "+transcriptModelStartSQL, "run", 5000)
	if err != nil {
		t.Fatal(err)
	}
	defer plan.Close()
	var details string
	for plan.Next() {
		var id, parent, unused int
		var detail string
		if err := plan.Scan(&id, &parent, &unused, &detail); err != nil {
			t.Fatal(err)
		}
		details += detail + "\n"
	}
	if err := plan.Err(); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(details, "SEARCH run_events USING INDEX idx_run_events_primary_model_start") || strings.Contains(details, "TEMP B-TREE") {
		t.Fatalf("unbounded seed lookup: %s", details)
	}
}
