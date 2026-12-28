package httpapi

import (
	"database/sql"
	"net/http"
	"net/url"
	"strconv"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
)

func TestThreadTranscriptOnlyReadsModelSeedForDisplayedRows(t *testing.T) {
	cases := []struct {
		name               string
		roles              []string
		freshStart         bool
		malformedLookahead bool
	}{
		{name: "pure_users", roles: []string{"user", "user", "user"}},
		{name: "discarded_assistant", roles: []string{"assistant", "user"}},
		{name: "discarded_malformed_start", malformedLookahead: true, roles: []string{"user"}},
		{name: "required_bad_seed", roles: []string{"user", "user", "assistant"}},
		{name: "fresh_start_supersedes_bad_history", freshStart: true, roles: []string{"assistant"}},
		{name: "fresh_start_across_user_rows", freshStart: true, roles: []string{"user", "user", "assistant"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newAPIFixture(t)
			thread, err := f.store.GetThreadByRun(t.Context(), f.run.ID)
			if err != nil {
				t.Fatal(err)
			}
			db, err := sql.Open("sqlite3", f.dbPath)
			if err != nil {
				t.Fatal(err)
			}
			defer db.Close()
			checkOne := func(q string, args ...any) {
				t.Helper()
				result, err := db.Exec(q, args...)
				if err != nil {
					t.Fatal(err)
				}
				n, err := result.RowsAffected()
				if err != nil || n != 1 {
					t.Fatalf("fixture changed %d rows, err=%v", n, err)
				}
			}
			const malformed = "legacy malformed start"
			checkOne(`UPDATE run_events SET payload_json=? WHERE run_id=? AND type=? AND source='model_gateway'`,
				malformed, f.run.ID, events.ModelStartedEvent)
			add := func(role, text string) {
				t.Helper()
				if _, err := f.store.SaveSessionMessage(t.Context(), session.NewMessage(f.run.SessionID, role, text)); err != nil {
					t.Fatal(err)
				}
			}
			if tc.freshStart || tc.malformedLookahead {
				// Make a synthetic historical start in a fresh event row after the
				// corrupted original one, before the user/assistant messages under test.
				add("user", "historical model start placeholder")
				payload := malformed
				if tc.freshStart {
					payload = `{"provider":"fresh-provider","model":"fresh-model","attempt_id":"fresh-attempt","model_attempt":7}`
				}
				checkOne(`UPDATE run_events SET type=?,source='model_gateway',payload_json=? WHERE run_id=? AND sequence=(SELECT MAX(sequence) FROM run_events WHERE run_id=?) AND type=?`,
					events.ModelStartedEvent, payload, f.run.ID, f.run.ID, events.SessionMessageEvent)
			}
			textAt := func(i int) string { return "displayed history " + strconv.Itoa(i) }
			for i, role := range tc.roles {
				add(role, textAt(i))
			}
			endpoint := "/api/v1/threads/" + thread.ID + "/transcript"
			checkError := func(cursor string, limit int) {
				t.Helper()
				path := endpoint + "?limit=" + strconv.Itoa(limit)
				if cursor != "" {
					path += "&cursor=" + url.QueryEscape(cursor)
				}
				response := f.get(t, path)
				if response.Code < http.StatusBadRequest {
					t.Fatalf("malformed history actually needed for attribution did not fail: %s", response.Body.String())
				}
			}
			if tc.name == "required_bad_seed" {
				checkError("", 1)
				return
			}
			read := func(cursor string, limit int) ([]ThreadTranscriptItemView, string) {
				t.Helper()
				path := endpoint + "?limit=" + strconv.Itoa(limit)
				if cursor != "" {
					path += "&cursor=" + url.QueryEscape(cursor)
				}
				var rows []ThreadTranscriptItemView
				page := decodeData(t, f.get(t, path), &rows).Page
				if page == nil || page.NextCursor == "" {
					t.Fatalf("missing next cursor: %+v", page)
				}
				return rows, page.NextCursor
			}
			checkMessage := func(row ThreadTranscriptItemView, i int) {
				t.Helper()
				if row.Detail != textAt(i) {
					t.Fatalf("wanted %s, got %+v", textAt(i), row)
				}
				if tc.roles[i] == "user" {
					if row.Model != "" || row.ModelAttempt != 0 || row.AttemptID != "" {
						t.Fatalf("user inherited model attribution: %+v", row)
					}
				} else if row.Model != "fresh-provider / fresh-model" || row.ModelAttempt != 7 || row.AttemptID != "fresh-attempt" {
					t.Fatalf("lost valid model attribution: %+v", row)
				}
			}
			rows, cursor := read("", 1)
			if len(rows) != 1 {
				t.Fatalf("wanted exactly one item, got %+v", rows)
			}
			checkMessage(rows[0], len(tc.roles)-1)
			if tc.name == "discarded_assistant" {
				checkError(cursor, 1)
				return
			}
			if tc.name == "discarded_malformed_start" {
				// Showing an old malformed call alone uses the legacy empty
				// attribution projection; it must not demand prior model metadata.
				rows, _ = read(cursor, 1)
				if len(rows) != 1 || rows[0].Kind != "model_call" || rows[0].Model != "" || rows[0].AttemptID != "" || rows[0].ModelAttempt != 0 {
					t.Fatalf("isolated malformed start changed its legacy projection: %+v", rows)
				}
				return
			}
			if len(tc.roles) > 1 {
				rows, cursor = read(cursor, 1)
				if len(rows) != 1 {
					t.Fatalf("wanted exactly one item, got %+v", rows)
				}
				checkMessage(rows[0], len(tc.roles)-2)
			}
			// A single page can also include the valid primary start and all
			// following messages, even if a malformed older start is discarded.
			if tc.freshStart {
				rows, _ = read("", len(tc.roles)+1)
				if len(rows) != len(tc.roles)+1 || rows[0].Kind != "model_call" {
					t.Fatalf("expected the new start and messages in one page, got %+v", rows)
				}
				for i := range tc.roles {
					checkMessage(rows[i+1], i)
				}
			} else {
				rows, _ = read("", 2)
				if len(rows) != 2 {
					t.Fatalf("wanted exactly two items, got %+v", rows)
				}
				checkMessage(rows[0], len(tc.roles)-2)
				checkMessage(rows[1], len(tc.roles)-1)
			}
		})
	}
}

func TestThreadTranscriptMalformedLatestStartCannotBorrowOlderIdentity(t *testing.T) {
	f := newAPIFixture(t) // Its existing, valid root start is deliberately kept.
	thread, err := f.store.GetThreadByRun(t.Context(), f.run.ID)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite3", f.dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	add := func(role, text string) {
		t.Helper()
		if _, err := f.store.SaveSessionMessage(t.Context(), session.NewMessage(f.run.SessionID, role, text)); err != nil {
			t.Fatal(err)
		}
	}
	start := func(payload string) {
		t.Helper()
		add("user", "synthetic historical start placeholder")
		result, err := db.Exec(`UPDATE run_events SET type=?,source='model_gateway',payload_json=? WHERE run_id=? AND sequence=(SELECT MAX(sequence) FROM run_events WHERE run_id=?) AND type=?`,
			events.ModelStartedEvent, payload, f.run.ID, f.run.ID, events.SessionMessageEvent)
		if err != nil {
			t.Fatal(err)
		}
		n, err := result.RowsAffected()
		if err != nil || n != 1 {
			t.Fatalf("fixture changed %d rows, err=%v", n, err)
		}
	}

	start("legacy malformed primary start")
	add("assistant", "reply after malformed start")
	path := "/api/v1/threads/" + thread.ID + "/transcript?limit="
	for _, limit := range []string{"1", "2", "100"} {
		t.Run("unreadable_latest_limit_"+limit, func(t *testing.T) {
			response := f.get(t, path+limit)
			if response.Code < http.StatusBadRequest {
				t.Fatalf("limit %s silently projected the reply or borrowed an older model: %s", limit, response.Body.String())
			}
		})
	}

	start(`{"provider":"recovered-provider","model":"recovered-model","attempt_id":"recovered-attempt","model_attempt":8}`)
	add("assistant", "reply after recovered primary start")
	for _, limit := range []string{"1", "2"} {
		t.Run("recovered_latest_limit_"+limit, func(t *testing.T) {
			var rows []ThreadTranscriptItemView
			decodeData(t, f.get(t, path+limit), &rows)
			if len(rows) == 0 {
				t.Fatal("missing recovered reply")
			}
			row := rows[len(rows)-1]
			if row.Detail != "reply after recovered primary start" || row.Model != "recovered-provider / recovered-model" || row.AttemptID != "recovered-attempt" || row.ModelAttempt != 8 {
				t.Fatalf("limit %s lost valid recovered identity: %+v", limit, row)
			}
		})
	}
}
