package httpapi

import (
	"database/sql"
	"net/http"
	"strconv"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
)

func TestThreadTranscriptUnreadableStartNeverFallsBackAcrossPages(t *testing.T) {
	for _, fresh := range []bool{false, true} {
		name := "unreadable"
		if fresh {
			name = "fresh start after unreadable"
		}
		t.Run(name, func(t *testing.T) {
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
			add := func(role, text string) {
				t.Helper()
				if _, err := f.store.SaveSessionMessage(t.Context(), session.NewMessage(f.run.SessionID, role, text)); err != nil {
					t.Fatal(err)
				}
			}
			start := func(payload string) {
				t.Helper()
				add("user", "historical start placeholder")
				result, err := db.Exec(`UPDATE run_events SET type=?,source='model_gateway',payload_json=? WHERE run_id=? AND sequence=(SELECT MAX(sequence) FROM run_events WHERE run_id=?) AND type=?`, events.ModelStartedEvent, payload, f.run.ID, f.run.ID, events.SessionMessageEvent)
				if err != nil {
					t.Fatal(err)
				}
				n, err := result.RowsAffected()
				if err != nil || n != 1 {
					t.Fatalf("historical fixture changed %d rows: %v", n, err)
				}
			}
			// Keep the fixture's real older start intact, then insert an unreadable
			// newer root start. Pagination must never attribute the following reply
			// to that older model, even when the broken start is the first visible row.
			start("legacy malformed start")
			if fresh {
				start(`{"provider":"fresh-provider","model":"fresh-model","attempt_id":"fresh-attempt","model_attempt":7}`)
			}
			const reply = "reply following newer start"
			add("assistant", reply)
			for _, limit := range []int{1, 2, 3, 100} {
				path := "/api/v1/threads/" + thread.ID + "/transcript?limit=" + strconv.Itoa(limit)
				response := f.get(t, path)
				if !fresh {
					if response.Code < http.StatusBadRequest {
						t.Errorf("limit=%d returned a transcript despite the producing start being unreadable: %s", limit, response.Body.String())
					}
					continue
				}
				var rows []ThreadTranscriptItemView
				decodeData(t, response, &rows)
				if len(rows) == 0 {
					t.Fatalf("limit=%d produced no reply", limit)
				}
				got := rows[len(rows)-1]
				if got.Detail != reply || got.Model != "fresh-provider / fresh-model" || got.AttemptID != "fresh-attempt" || got.ModelAttempt != 7 {
					t.Errorf("limit=%d received incorrect fresh attribution: %+v", limit, got)
				}
			}
		})
	}
}
