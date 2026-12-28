package threadtranscript

import (
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
)

func TestUnreadablePrimaryModelStartOnlyBlocksConsumingReply(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	start := func(run string, ordinal, seq int64, payload string) Source {
		return eventSource(run, ordinal, seq, events.ModelStartedEvent, payload, now)
	}
	reply := func(run string, ordinal, seq int64) Source {
		return eventSource(run, ordinal, seq, events.SessionMessageEvent, `{"role":"assistant","source_kind":"model_response","content":"reply"}`, now)
	}
	older := start("run-1", 1, 1, `{"provider":"old","model":"old-model","attempt_id":"older","model_attempt":2}`)
	broken := start("run-1", 1, 2, "unreadable legacy payload")
	consumer := reply("run-1", 1, 3)
	fresh := start("run-1", 1, 3, `{"provider":"fresh","model":"fresh-model","attempt_id":"fresh","model_attempt":7}`)
	recovered := reply("run-1", 1, 4)
	otherRun := reply("run-2", 2, 1)
	user := eventSource("run-1", 1, 3, events.SessionMessageEvent, `{"role":"user","source_kind":"operator_message","content":"user"}`, now)
	childBroken := start("run-1", 1, 2, "unreadable child payload")
	childBroken.Event.Source = "specialist_model_gateway"
	copied := eventSource("run-1", 1, 3, events.ModelPublicCommentaryEvent, `{"text":"copy","source_event_id":"origin"}`, now)
	copied.Event.Source = "thread_branch"
	if IsUnreadablePrimaryModelStart(older.Event) || !IsUnreadablePrimaryModelStart(broken.Event) || IsUnreadablePrimaryModelStart(childBroken.Event) {
		t.Fatal("bad start classification mismatch")
	}
	for _, tc := range []struct {
		name                   string
		source                 []Source
		wantModel, wantAttempt string
		wantNumber             int
		wantError              bool
	}{
		{"newest broken", []Source{consumer, broken, older}, "", "", 0, true},
		{"broken in fresh later run", []Source{older, start("run-2", 2, 1, "broken start"), reply("run-2", 2, 2)}, "", "", 0, true},
		{"broken alone", []Source{broken}, "", "", 0, false},
		{"broken then user", []Source{broken, user}, "", "", 0, false},
		{"broken then copied", []Source{broken, copied}, "", "", 0, false},
		{"valid after broken", []Source{older, broken, fresh, recovered}, "fresh / fresh-model", "fresh", 7, false},
		{"new run clears broken", []Source{older, broken, otherRun}, "", "", 0, false},
		{"unreadable child does not replace root", []Source{older, childBroken, consumer}, "old / old-model", "older", 2, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			items, err := Build("thread-1", tc.source)
			if tc.wantError {
				if err == nil || !strings.Contains(err.Error(), "malformed JSON") {
					t.Fatalf("unreadable producing model did not block attribution: %+v %v", items, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if len(items) == 0 {
				t.Fatal("no projection")
			}
			got := items[len(items)-1]
			if got.Model != tc.wantModel || got.AttemptID != tc.wantAttempt || got.ModelAttempt != tc.wantNumber {
				t.Fatalf("wrong attribution: %+v", got)
			}
		})
	}
}
