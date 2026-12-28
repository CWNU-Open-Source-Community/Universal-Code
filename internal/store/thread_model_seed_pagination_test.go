package store

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/threadtranscript"
)

func modelSeedFixtureStart(t *testing.T, st *SQLiteStore, run domain.Run, provider, model, attempt string, number int, purpose string) string {
	t.Helper()
	return appendReplyUpdateEvent(t, st, run, events.ModelStartedEvent, "model_gateway", map[string]any{
		"provider": provider, "model": model, "attempt_id": attempt, "model_attempt": number, "purpose": purpose,
	})
}

func modelSeedFixtureMalformed(t *testing.T, st *SQLiteStore, run domain.Run) {
	t.Helper()
	id := modelSeedFixtureStart(t, st, run, "local", "legacy", "legacy-attempt", 1, "")
	if _, err := st.db.Exec("UPDATE run_events SET payload_json='not json' WHERE event_id=?", id); err != nil {
		t.Fatal(err)
	}
}

func modelSeedFixtureUser(t *testing.T, st *SQLiteStore, run domain.Run, value string) {
	t.Helper()
	if _, err := st.SaveSessionMessage(t.Context(), session.NewMessage(run.SessionID, "user", value)); err != nil {
		t.Fatal(err)
	}
}

func modelSeedFixturePage(t *testing.T, st *SQLiteStore, thread string, limit int) []threadtranscript.Item {
	t.Helper()
	source, err := st.ListThreadTranscriptSourceBefore(t.Context(), thread, 0, 0, limit)
	if err != nil {
		t.Fatal(err)
	}
	items, err := threadtranscript.Build(thread, source)
	if err != nil {
		t.Fatal(err)
	}
	return items
}

func TestThreadTranscriptModelSeedOnlyReadsNeededHistory(t *testing.T) {
	for _, tc := range []struct {
		name   string
		append func(*testing.T, *SQLiteStore, domain.Run)
		check  func(*testing.T, []threadtranscript.Item)
	}{
		{"user-only", func(t *testing.T, st *SQLiteStore, run domain.Run) {
			modelSeedFixtureUser(t, st, run, "fresh input")
		}, func(t *testing.T, items []threadtranscript.Item) {
			if len(items) != 1 || items[0].Detail != "fresh input" || items[0].Model != "" {
				t.Fatalf("wrong user projection %#v", items)
			}
		}},
		{"non-public-session-message", func(t *testing.T, st *SQLiteStore, run domain.Run) {
			if _, err := st.SaveSessionMessage(t.Context(), session.NewEvidenceMessage(run.SessionID, session.SourceToolResult, "model-seed-fixture-tool", "fixture tool evidence")); err != nil {
				t.Fatal(err)
			}
		}, func(t *testing.T, items []threadtranscript.Item) {
			if len(items) != 0 {
				t.Fatalf("non-public message projected: %#v", items)
			}
		}},
		{"copied-branch-commentary", func(t *testing.T, st *SQLiteStore, run domain.Run) {
			appendReplyUpdateEvent(t, st, run, events.ModelPublicCommentaryEvent, "thread_branch", map[string]string{"text": "copied earlier answer", "source_event_id": "branch-origin"})
		}, func(t *testing.T, items []threadtranscript.Item) {
			if len(items) != 1 || items[0].SourceRef != "branch-assistant:branch-origin" || items[0].Model != "" || items[0].AttemptID != "" {
				t.Fatalf("copied history misattributed: %#v", items)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			st, run := replyUpdateFixture(t)
			modelSeedFixtureMalformed(t, st, run)
			tc.append(t, st, run)
			tc.check(t, modelSeedFixturePage(t, st, domain.InitialThreadID(run.ID), 1))
		})
	}
	t.Run("in-page-valid-start-supersedes-unconsumed-malformed-start", func(t *testing.T) {
		st, run := replyUpdateFixture(t)
		modelSeedFixtureMalformed(t, st, run)
		modelSeedFixtureUser(t, st, run, "earliest visible row")
		modelSeedFixtureStart(t, st, run, "local", "valid", "valid-attempt", 2, "")
		branchReplyEvent(t, st, run, "fresh answer")
		items := modelSeedFixturePage(t, st, domain.InitialThreadID(run.ID), 3)
		if len(items) != 3 || items[2].Detail != "fresh answer" || items[2].Model != "local / valid" || items[2].AttemptID != "valid-attempt" || items[2].ModelAttempt != 2 {
			t.Fatalf("new start did not own answer: %#v", items)
		}
	})
	t.Run("consumer-still-reports-malformed", func(t *testing.T) {
		st, run := replyUpdateFixture(t)
		modelSeedFixtureMalformed(t, st, run)
		branchReplyEvent(t, st, run, "consumer")
		_, err := st.ListThreadTranscriptSourceBefore(t.Context(), domain.InitialThreadID(run.ID), 0, 0, 1)
		if err == nil || !strings.Contains(err.Error(), "malformed JSON") {
			t.Fatalf("expected malformed seed only on actual consumption: %v", err)
		}
	})
}

func TestThreadTranscriptModelSeedAcrossRunsAndPages(t *testing.T) {
	st, first := replyUpdateFixture(t)
	ctx := t.Context()
	thread := domain.InitialThreadID(first.ID)
	firstCall := modelSeedFixtureStart(t, st, first, "local", "first", "attempt-one", 1, "")
	firstReply := branchReplyEvent(t, st, first, "first answer")
	modelSeedFixtureStart(t, st, first, "local", "compressor", "attempt-one", 2, "context_compaction")
	appendReplyUpdateEvent(t, st, first, events.ModelStartedEvent, "specialist_model_gateway", map[string]any{"provider": "local", "model": "specialist", "agent_id": "fixture-agent", "agent_attempt_id": "child-attempt", "model_attempt": 3})
	modelSeedFixtureUser(t, st, first, "input gap")
	lateFirst := branchReplyEvent(t, st, first, "later answer of first attempt")
	modelSeedFixtureStart(t, st, first, "local", "second", "attempt-two", 2, "")
	secondReply := branchReplyEvent(t, st, first, "second answer")
	runs := application.NewRunService(st)
	if _, err := runs.Start(ctx, first.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := runs.Fail(ctx, first.ID, "fixture transition"); err != nil {
		t.Fatal(err)
	}
	continued, err := application.NewThreadService(st).Submit(ctx, application.SubmitThreadMessageRequest{
		Version: domain.ThreadMessageProtocolVersion, ThreadID: thread, Content: "continue", OperationKey: "model-seed-fixture-successor", RequestedBy: "test_operator",
	})
	if err != nil {
		t.Fatal(err)
	}
	if continued.Run.ID == first.ID {
		t.Fatal("expected new run")
	}
	orphan := branchReplyEvent(t, st, continued.Run, "answer before successor first start")
	modelSeedFixtureStart(t, st, continued.Run, "local", "successor", "attempt-next", 1, "")
	last := branchReplyEvent(t, st, continued.Run, "successor answer")
	type attr struct {
		Model, Attempt string
		Number         int
	}
	expected := map[string]attr{
		firstReply:  {"local / first", "attempt-one", 1},
		lateFirst:   {"local / first", "attempt-one", 1},
		secondReply: {"local / second", "attempt-two", 2},
		orphan:      {"", "", 0},
		last:        {"local / successor", "attempt-next", 1},
	}
	var total int
	if err := st.db.QueryRow("SELECT count(*) FROM run_events WHERE run_id IN (?,?)", first.ID, continued.Run.ID).Scan(&total); err != nil {
		t.Fatal(err)
	}
	total += 2
	for _, pageSize := range []int{1, 2, 3, 4, 5, 6, 7, total} {
		t.Run(fmt.Sprintf("page-size-%d", pageSize), func(t *testing.T) {
			var ordinal, seq int64
			seen := make(map[string]attr)
			count := 0
			for i := 0; i <= total; i++ {
				source, err := st.ListThreadTranscriptSourceBefore(ctx, thread, ordinal, seq, pageSize)
				if err != nil {
					t.Fatal(err)
				}
				if len(source) == 0 {
					break
				}
				count += len(source)
				items, err := threadtranscript.Build(thread, source)
				if err != nil {
					t.Fatal(err)
				}
				for _, item := range items {
					if item.ID == firstCall && (item.Model != "local / first" || item.AttemptID != "attempt-one") {
						t.Fatalf("actual model start changed: %#v", item)
					}
					if _, wanted := expected[item.ID]; !wanted {
						continue
					}
					if _, duplicate := seen[item.ID]; duplicate {
						t.Fatalf("duplicate reply %s", item.ID)
					}
					seen[item.ID] = attr{item.Model, item.AttemptID, item.ModelAttempt}
				}
				tail := source[len(source)-1]
				ordinal, seq = tail.Ordinal, tail.Sequence
			}
			if count != total || !reflect.DeepEqual(seen, expected) {
				t.Fatalf("source total %d/%d; model identities: got %#v want %#v", count, total, seen, expected)
			}
		})
	}
}

func TestThreadTranscriptModelSeedDistinguishesPageLookahead(t *testing.T) {
	st, run := replyUpdateFixture(t)
	ctx := t.Context()
	thread := domain.InitialThreadID(run.ID)
	// Valid lookahead start is omitted from projection, but its metadata
	// must remain available to a later physical answer.
	modelSeedFixtureStart(t, st, run, "local", "producer", "attempt-good", 4, "")
	id := branchReplyEvent(t, st, run, "produced answer")
	rows, more, err := st.ListThreadTranscriptSourcePage(ctx, thread, 0, 0, 1)
	if err != nil || !more || len(rows) != 1 {
		t.Fatalf("page: %v %v %v", rows, more, err)
	}
	items, err := threadtranscript.Build(thread, rows)
	if err != nil || len(items) != 1 || items[0].ID != id || items[0].Model != "local / producer" || items[0].AttemptID != "attempt-good" || items[0].ModelAttempt != 4 {
		t.Fatalf("lookahead model start was lost or shown: %#v %v", items, err)
	}

	// The next historical area intentionally has one unreadable start.
	// The legacy exact-limit API must still fail for a visible consumer;
	// the page API must not fail due solely to an undisplayed lookahead.
	modelSeedFixtureMalformed(t, st, run)
	invalidReply := branchReplyEvent(t, st, run, "requires bad history")
	modelSeedFixtureUser(t, st, run, "input unaffected by bad history")
	rows, more, err = st.ListThreadTranscriptSourcePage(ctx, thread, 0, 0, 1)
	if err != nil || !more || len(rows) != 1 {
		t.Fatalf("user page should ignore lookahead: %v %v %v", rows, more, err)
	}
	items, err = threadtranscript.Build(thread, rows)
	if err != nil || len(items) != 1 || items[0].Detail != "input unaffected by bad history" || items[0].Model != "" {
		t.Fatalf("wrong user projection: %#v %v", items, err)
	}
	_, err = st.ListThreadTranscriptSourceBefore(ctx, thread, 0, 0, 2)
	if err == nil || !strings.Contains(err.Error(), "malformed JSON") {
		t.Fatalf("exact-limit includes actual bad consumer %s: %v", invalidReply, err)
	}
	tail := rows[len(rows)-1]
	_, _, err = st.ListThreadTranscriptSourcePage(ctx, thread, tail.Ordinal, tail.Sequence, 1)
	if err == nil || !strings.Contains(err.Error(), "malformed JSON") {
		t.Fatalf("actual bad lookahead consumer not reported: %v", err)
	}
}
